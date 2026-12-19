package claudeinject

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
)

// Worker bridge constants, mirrored byte-for-byte from Code Sandbox's
// split-sdk.cjs (worker-grant.mjs). They are the wire contract between the
// split SDK and the worker it spawns; changing them breaks worker admission.
const (
	// workerBridgeLabel is the HMAC label the worker grant token is keyed on.
	workerBridgeLabel = "code-sandbox-worker-bridge/1"
	// workerGrantKeyBytes is the length of the grant key the split SDK requires
	// (parseWorkerGrant checks key.length === 32).
	workerGrantKeyBytes = 32
	// workerCapacity is the advertised concurrent capacity the worker reports in
	// its ready frame (split-sdk caps it at WORKER_CAPACITY = 16).
	workerCapacity = 16
)

// WorkerGrant is the split SDK worker grant: the JSON the split SDK hands to the
// worker (via the owner pipe / worker grant fd) so the worker can prove it is
// the managed sandbox worker and not an impostor. launch_id is the 32-hex launch
// identifier; key is the 32-byte secret, base64url encoded.
type WorkerGrant struct {
	LaunchID string `json:"launch_id"`
	Key      string `json:"key"`
}

// NewSecret returns a fresh 32-byte secret, base64url encoded, suitable for the
// split SDK's Secret / ControlSecret bearer credentials. It is cryptographically
// random so a worker admission can never be guessed or replayed.
func NewSecret() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		// crypto/rand never fails on supported platforms; fall back to a
		// deterministic-but-unique value only defensively.
		return base64.RawURLEncoding.EncodeToString([]byte(NewLaunchID() + NewLaunchID()))
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// NewWorkerGrant builds a worker grant for launchID. The key is 32 random bytes
// (base64url) and launchID is the caller's 32-hex launch identifier, matching
// what split-sdk.cjs's parseWorkerGrant validates.
func NewWorkerGrant(launchID string) WorkerGrant {
	key := make([]byte, workerGrantKeyBytes)
	if _, err := rand.Read(key); err != nil {
		// Defensive fallback: still 32 bytes so the length check passes.
		copy(key, []byte(launchID+launchID))
	}
	return WorkerGrant{
		LaunchID: launchID,
		Key:      base64.RawURLEncoding.EncodeToString(key),
	}
}

// NewSplitConfig builds a complete SplitSDKConfig with every runtime field the
// split SDK reads, so the injection can actually reach the worker and admit
// requests. It is the launcher-side equivalent of Code Sandbox's split SDK
// provisioning:
//
//   - hostExecutable: the Claude Code CLI the split SDK spawns to execute Code
//     tools locally (NOT Claude Desktop itself).
//   - workerCommand / workerStopCommand: the sandbox worker process the split
//     SDK spawns as its execution peer (the Lee-sandbox equivalent of Code
//     Sandbox's code-sandbox-guestd).
//   - secret / controlSecret: fresh bearer secrets for relay admission and the
//     auth control channel.
//   - workerGrant: the { launch_id, key } grant the worker must present.
//
// hostExecutable and workerCommand are caller-supplied so the launcher can point
// them at the real Claude Code CLI and the sandbox worker binary. Secrets and the
// grant are generated here so they are always fresh and never reused.
func NewSplitConfig(hostExecutable string, workerCommand, workerStopCommand []string, launchID, desktopVersion, usageDir string) *SplitSDKConfig {
	return &SplitSDKConfig{
		HostExecutable:          hostExecutable,
		WorkerCommand:           workerCommand,
		WorkerStopCommand:       workerStopCommand,
		WorkerGrant:             marshalWorkerGrant(NewWorkerGrant(launchID)),
		Secret:                  NewSecret(),
		ControlSecret:           NewSecret(),
		DesktopVersion:          desktopVersion,
		UsageDir:                usageDir,
		LeaseMs:                 30000,
		AdmissionQueueLimit:     64,
		AdmissionQueueTimeoutMs: 60000,
		RetirementQuarantineMs:  30000,
	}
}

// marshalWorkerGrant encodes a WorkerGrant as its JSON wire form. The split SDK
// stores config.workerGrant as an opaque string and parses it back with
// parseWorkerGrant when the worker is spawned.
func marshalWorkerGrant(g WorkerGrant) string {
	b, _ := jsonMarshal(g)
	return string(b)
}

// GrantToken computes the worker bridge token for a grant and nonce, mirroring
// split-sdk.cjs's workerToken(): HMAC-SHA256(key, LABEL \x00 launchId \x00 nonce),
// hex-encoded, prefixed with the nonce. The launcher uses this to pre-authenticate
// a worker, and the worker verifies it against the grant it receives.
func (g WorkerGrant) GrantToken(nonce string) string {
	return workerBridgeToken(g.LaunchID, g.Key, nonce)
}

// workerBridgeToken is the shared HMAC used by both the split SDK (workerToken)
// and the worker to prove knowledge of the grant key.
func workerBridgeToken(launchID, keyB64, nonce string) string {
	key, err := base64.RawURLEncoding.DecodeString(keyB64)
	if err != nil {
		return ""
	}
	sum := hmacSHA256(key, workerBridgeLabel+"\x00"+launchID+"\x00"+nonce)
	return nonce + "." + hex.EncodeToString(sum)
}
