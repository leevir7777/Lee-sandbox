// Package claudeinject implements Claude Desktop isolation through patched-ASAR
// injection, aligned with Code Sandbox's runtime hook model.
//
// The isolation model (reconstructed from Code Sandbox's shipped binaries):
//
//  1. Before launching Claude Desktop, the original app.asar is preserved as
//     app.asar.upstream and the preloader chunk (.vite/build/index.pre.js) has
//     a single `require("../../../cs.cjs");` stub prepended before its
//     require("./index.js") anchor. The archive is rebuilt in place (integrity
//     blocks recomputed) so it remains a valid Electron ASAR.
//  2. cs.cjs sits in the resources directory beside app.asar. It authenticates
//     the launch (CS_CLAUDE_OWNER_PID must match ppid), then require()s
//     bootstrap.cjs (via CS_C).
//  3. bootstrap.cjs wraps Node's Module._load to intercept specific app.asar
//     chunks (located by a sha256 contract) and rewrites their behaviour at
//     runtime — leaving the upstream chunks otherwise byte-identical so their
//     V8 code cache stays valid across Claude updates.
//
// This package owns the Go-side of that mechanism: the embedded scripts, the
// launch profile (CS_CLAUDE_PROFILE), the desktop contract, and the ASAR
// rewrite.
package claudeinject

import (
	"embed"
	"io/fs"
)

// Scripts holds every .cjs module injected beside the patched app.asar.
// cs.cjs is the entry stub; bootstrap.cjs is the loader that installs the
// Module._load hooks. The remaining files are sibling modules bootstrap.cjs
// require()s from the directory that also holds the profile JSON.
//
//go:embed assets/*.cjs
var Scripts embed.FS

// Script reads one embedded module by base name (e.g. "bootstrap.cjs").
// It returns the raw source and an error if the name is not embedded.
func Script(name string) (string, error) {
	b, err := fs.ReadFile(Scripts, "assets/"+name)
	return string(b), err
}

// ScriptNames returns the sorted base names of every embedded module.
func ScriptNames() []string {
	entries, err := fs.ReadDir(Scripts, "assets")
	if err != nil {
		return nil
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			names = append(names, e.Name())
		}
	}
	return names
}
