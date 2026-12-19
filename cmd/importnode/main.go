// Command importnode imports a single share-link node into a Lee Sandbox
// profile, selects it as the exit, applies the revision and writes the cage
// config, mirroring the workbench proxy import+select+apply flow without a VM.
package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/leevir7777/Lee-sandbox/internal/cage"
	"github.com/leevir7777/Lee-sandbox/internal/managedproxy"
)

func main() {
	if len(os.Args) != 4 {
		fmt.Fprintln(os.Stderr, "usage: importnode <configPath> <nodeName> <shareLink>")
		os.Exit(2)
	}
	configPath := os.Args[1]
	nodeName := os.Args[2]
	link := os.Args[3]
	profile := profileDir(configPath)

	cfg, err := cage.Load(configPath)
	if err != nil {
		fatal("load cage config: %v", err)
	}
	store, err := managedproxy.Load(profile)
	if err != nil {
		fatal("load proxy store: %v", err)
	}

	data := []byte(strings.TrimSpace(link))
	if err := store.Import(nodeName, "", data, "", 0, ""); err != nil {
		fatal("import node: %v", err)
	}
	if store.Count() == 0 {
		fatal("import node: no node imported", nil)
	}
	// The last source is the newly imported one; select its single node.
	src := store.Sources[len(store.Sources)-1]
	if len(src.Nodes) == 0 {
		fatal("import node: imported source has no nodes", nil)
	}
	node := src.Nodes[0]
	store.Selected = node.ID
	store.Chain = nil
	store.RouteHops = nil

	store.Revision = managedproxy.Token()
	store.GuestDNS = cfg.DNSEndpoints()
	store.BootstrapDNS = cfg.BootstrapEndpoints()

	if _, err := store.Route(); err != nil {
		fatal("resolve route: %v", err)
	}
	if err := store.Save(profile); err != nil {
		fatal("save store: %v", err)
	}

	cfg.ProxyURL = store.Endpoint()
	cfg.ProxyRevision = store.Revision
	if err := writeConfig(configPath, cfg); err != nil {
		fatal("write config: %v", err)
	}

	fmt.Printf("node=%s name=%q type=%s\n", node.ID, node.Name, node.Type)
	fmt.Printf("endpoint=%s\n", store.Endpoint())
	fmt.Printf("port=%d revision=%s\n", store.Port, store.Revision)
}

func profileDir(configPath string) string {
	i := strings.LastIndexAny(configPath, "/\\")
	if i < 0 {
		return "."
	}
	return configPath[:i]
}

func writeConfig(path string, cfg cage.Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o600)
}

func fatal(format string, v ...any) {
	if v != nil {
		fmt.Fprintf(os.Stderr, "error: "+format+"\n", v...)
	} else {
		fmt.Fprintln(os.Stderr, "error: "+format)
	}
	os.Exit(1)
}
