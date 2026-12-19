#!/usr/bin/env bash
# Lee Sandbox guest network isolation (aligned with Code Sandbox's
# code-sandbox-guestd firewall-sync).
#
# Code Sandbox enforces per-sandbox egress with an inet nftables table named
# code_sandbox whose output chain defaults to DROP. Every process inside the
# guest may only reach: loopback, established replies, the sandbox DNS
# (dns-lockdown), the host proxy (host-proxy-only), and the sing-box upstream
# (singbox-upstream). Everything else hits default-deny.
#
# Lee Sandbox mirrors the same table shape and rule semantics, using the same
# chain/comment names so behavior is 1:1. The proxy core (mihomo) lives on the
# host and is reached through the host gateway; the guest never talks to the
# internet directly, on any driver (QEMU, VZ, WSL2, HCS).
#
# Usage (runs inside the guest):
#   guest-firewall.sh sync  --config /run/lee-sandbox/guest-runtime/config.json
#   guest-firewall.sh clear
#   guest-firewall.sh status
#   guest-firewall.sh allow  <ip> <port> [comment]
set -euo pipefail

TABLE="inet lee_sandbox"
CHAIN="output"

# default-deny is the final policy; earlier rules grant specific allowances.
# Comment names match Code Sandbox's for parity: loopback, established-replies,
# dns-lockdown, host-proxy-only, singbox-upstream, managed-tunnel,
# host-bridge-allow, guest-runtime-control, default-deny.

require_nft() {
  if ! command -v nft >/dev/null 2>&1; then
    echo "nft not found" >&2
    exit 1
  fi
}

workspace_uid() {
  # The unprivileged user whose traffic is gated. Code Sandbox uses "workspace";
  # Lee Sandbox uses "cage" for the desktop/agent account.
  id -u cage 2>/dev/null || echo "0"
}

host_gateway() {
  ip route show default 2>/dev/null | awk '{print $3; exit}' || true
}

read_config_value() {
  # Best-effort pull of a nested key from a JSON config, mirroring Code
  # Sandbox's /run/code-sandbox/guest-runtime/config.json. Keys are optional.
  local config="$1" expr="$2"
  [ -r "$config" ] || return 0
  command -v python3 >/dev/null 2>&1 || return 0
  python3 -c 'import json,sys; d=json.load(open(sys.argv[1])); print(eval(sys.argv[2]))' "$config" "$expr" 2>/dev/null || true
}

sync_firewall() {
  local config="${1:-}"
  require_nft
  local uid gw
  uid=$(workspace_uid)
  gw=$(host_gateway)

  # Proxy listen address/port come from the guest-runtime config when present;
  # otherwise defaults match the host core's mixed-port as forwarded in.
  local proxy_ip="${LEE_SANDBOX_PROXY_IP:-${gw:-127.0.0.1}}"
  local proxy_port="${LEE_SANDBOX_PROXY_PORT:-17896}"
  local dns_ip="${LEE_SANDBOX_DNS_IP:-${gw:-127.0.0.1}}"
  local dns_port="${LEE_SANDBOX_DNS_PORT:-53}"

  if [ -n "$config" ]; then
    local v
    v=$(read_config_value "$config" 'd.get("proxy",{}).get("listen_port") or d.get("proxy_port")')
    [ -n "$v" ] && proxy_port="$v"
    v=$(read_config_value "$config" 'd.get("dns",{}).get("listen_port") or d.get("dns_port")')
    [ -n "$v" ] && dns_port="$v"
  fi

  nft add table "$TABLE" 2>/dev/null || true
  nft add chain "$TABLE" "$CHAIN" '{ type filter hook output priority 0; policy drop; }' 2>/dev/null || true
  nft flush chain "$TABLE" "$CHAIN"

  # 1. loopback
  nft add rule "$TABLE" "$CHAIN" oif "lo" accept comment \"loopback\"

  # 2. established-replies
  nft add rule "$TABLE" "$CHAIN" ct state established,related accept comment \"established-replies\"

  # 3. dns-lockdown: only the sandbox DNS (the host core's DNS) may be queried.
  nft add rule "$TABLE" "$CHAIN" meta l4proto udp udp dport "$dns_port" ip daddr "$dns_ip" accept comment \"dns-lockdown\"
  nft add rule "$TABLE" "$CHAIN" meta l4proto tcp tcp dport "$dns_port" ip daddr "$dns_ip" accept comment \"dns-lockdown\"

  # 4. host-proxy-only: the host proxy core is the only TCP egress.
  nft add rule "$TABLE" "$CHAIN" meta l4proto tcp tcp dport "$proxy_port" ip daddr "$proxy_ip" accept comment \"host-proxy-only\"

  # 5. singbox-upstream: per-UID gating reserved for a guest-side proxy.
  if [ -n "${LEE_SANDBOX_SINGBOX_UID:-}" ]; then
    nft add rule "$TABLE" "$CHAIN" meta skuid "${LEE_SANDBOX_SINGBOX_UID}" counter accept comment \"singbox-upstream\"
  fi

  # 6. managed-tunnel: egress through the managed proxy tunnel (per-UID).
  if [ -n "${LEE_SANDBOX_TUNNEL_UID:-}" ]; then
    nft add rule "$TABLE" "$CHAIN" meta skuid "${LEE_SANDBOX_TUNNEL_UID}" counter accept comment \"managed-tunnel\"
  fi

  # 7. host-bridge-allow: explicit per-UID allowances to host services.
  if [ -n "${LEE_SANDBOX_BRIDGE_UID:-}" ]; then
    nft add rule "$TABLE" "$CHAIN" meta skuid "${LEE_SANDBOX_BRIDGE_UID}" counter accept comment \"host-bridge-allow\"
  fi

  # 8. guest-runtime-control: the runtime control plane stays reachable.
  if [ -n "${LEE_SANDBOX_CONTROL_UID:-}" ]; then
    nft add rule "$TABLE" "$CHAIN" meta skuid "${LEE_SANDBOX_CONTROL_UID}" counter accept comment \"guest-runtime-control\"
  fi

  # 9. default-deny is the chain policy (drop).
}

# allow_host_destination grants one workspace-UID process a specific host
# destination, mirroring Code Sandbox's dynamic insert before default-deny:
#   nft insert rule inet code_sandbox output position $deny_handle \
#     meta skuid "$workspace_uid" ip daddr $ip tcp dport $port \
#     counter accept comment "$comment"
allow_host_destination() {
  local ip port comment uid
  require_nft
  ip="${1:?ip required}"
  port="${2:?port required}"
  comment="${3:-host-bridge-allow}"
  uid=$(workspace_uid)
  nft insert rule "$TABLE" "$CHAIN" meta skuid "$uid" ip daddr "$ip" tcp dport "$port" counter accept comment \"$comment\"
}

clear_firewall() {
  command -v nft >/dev/null 2>&1 || return 0
  nft delete table "$TABLE" 2>/dev/null || true
}

status_firewall() {
  require_nft
  nft list chain "$TABLE" "$CHAIN" 2>/dev/null || { echo "no chain $TABLE $CHAIN"; return 1; }
}

case "${1:-}" in
  sync) shift; sync_firewall "${1:-}" ;;
  clear) clear_firewall ;;
  status) status_firewall ;;
  allow) shift; allow_host_destination "$@" ;;
  *) echo "usage: $0 {sync|clear|status|allow <ip> <port> [comment]}" >&2; exit 2 ;;
esac
