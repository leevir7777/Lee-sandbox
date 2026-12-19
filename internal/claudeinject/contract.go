package claudeinject

// DesktopContract is the JSON object Code Sandbox's launcher writes as
// profile.desktop_contract. It is the flattened, single-platform view of a
// versioned contract: the launcher selects platforms[hostPlatform] from the
// shipped contract table and merges the top-level force_local_feature_key and
// split_web_route_required. Field names and shapes mirror EXACTLY what
// bootstrap.cjs reads at runtime — they are the contract, not a Go-side choice.
//
// The chunk names below are app.asar-relative paths under .vite/build/, and
// each sha256 is the hex digest of the expected source. A mismatch aborts the
// launch (exit 79) instead of silently dropping isolation.
type DesktopContract struct {
	// MainChunk is the primary Electron main bundle entry. (bootstrap.cjs:
	// contract.main_chunk)
	MainChunk string `json:"main_chunk,omitempty"`
	// MainChunkSHA256 is the hex digest of main_chunk's source.
	MainChunkSHA256 string `json:"main_chunk_sha256,omitempty"`

	// TranscriptChunk is the chunk that renders the conversation transcript
	// (the "cowork" surface). (bootstrap.cjs: contract.transcript_chunk)
	TranscriptChunk string `json:"transcript_chunk,omitempty"`
	// TranscriptChunkSHA256 is the hex digest of transcript_chunk's source.
	TranscriptChunkSHA256 string `json:"transcript_chunk_sha256,omitempty"`

	// CodeSessionChunk is the chunk that owns Claude Code session execution.
	// (bootstrap.cjs: contract.code_session_chunk)
	CodeSessionChunk string `json:"code_session_chunk,omitempty"`
	// CodeSessionChunkSHA256 is the hex digest of code_session_chunk's source.
	// bootstrap requires it (64 lowercase hex) or it aborts with
	// "Code session module contract missing".
	CodeSessionChunkSHA256 string `json:"code_session_chunk_sha256,omitempty"`

	// SourceAsarSHA256 is the hex digest of the whole upstream app.asar, used
	// to verify the preserved original bundle before patching.
	SourceAsarSHA256 string `json:"source_asar_sha256,omitempty"`

	// TranscriptResolverExport names the export on the transcript chunk that
	// resolves a session transcript.
	TranscriptResolverExport string `json:"transcript_resolver_export,omitempty"`

	// AccountAPI names the exports on the main chunk that expose the native
	// desktop account API (fetch/origin/expected-account/mode), which bootstrap
	// re-binds to the isolated managed account surface.
	AccountAPI *AccountAPIContract `json:"account_api,omitempty"`

	// RemoteController pins the remote-controller module and its factory
	// exports, which bootstrap wraps to force local (host) execution.
	RemoteController *RemoteControllerContract `json:"remote_controller,omitempty"`

	// HostComputer is the native host-computer module contract: chunk path,
	// source sha256 and the exact browser-gate source anchors bootstrap
	// rewrites so Code/Cowork tools run on this computer.
	HostComputer *HostComputerContract `json:"host_computer,omitempty"`

	// BootstrapRefreshBefore is the source anchor bootstrap rewrites when it
	// refreshes the renderer bootstrap entry.
	BootstrapRefreshBefore string `json:"bootstrap_refresh_before,omitempty"`

	// BootstrapEntry pins the launcher/preload entry chunks for versions that
	// ship an explicit bootstrap entry (18.35363.2+).
	BootstrapEntry *BootstrapEntryContract `json:"bootstrap_entry,omitempty"`

	// CoworkPrompt is the Cowork prompt-builder contract: chunk path, source
	// sha256 and the ordered before/after patches applied to its source.
	CoworkPrompt *CoworkPromptContract `json:"cowork_prompt,omitempty"`

	// SplitSDKChunks pins the split SDK source modules; when present it must
	// agree with the split SDK's own sourceChunks() list.
	SplitSDKChunks []SplitSDKChunk `json:"split_sdk_chunks,omitempty"`

	// ForceLocalFeatureKey is the GrowthBook feature key the split web route
	// uses to force the local (host) execution branch.
	ForceLocalFeatureKey string `json:"force_local_feature_key,omitempty"`

	// SplitWebRouteRequired, when false, relaxes the requirement that the split
	// web route be bound before the renderer proceeds.
	SplitWebRouteRequired *bool `json:"split_web_route_required,omitempty"`
}

// AccountAPIContract names the exports bootstrap re-binds to the isolated
// managed account surface. (bootstrap.cjs: contract.account_api)
type AccountAPIContract struct {
	OriginExport          string `json:"origin_export"`
	FetchExport           string `json:"fetch_export"`
	ModeExport            string `json:"mode_export"`
	ExpectedAccountExport string `json:"expected_account_export"`
}

// RemoteControllerContract pins the remote-controller module and its factory
// exports. (bootstrap.cjs: contract.remote_controller)
type RemoteControllerContract struct {
	Chunk          string   `json:"chunk"`
	SHA256         string   `json:"sha256"`
	FactoryExports []string `json:"factory_exports"`
}

// HostComputerContract pins the native host-computer module and its trust-gate
// rewrite anchors. (bootstrap.cjs transformManagedHostComputerSource)
type HostComputerContract struct {
	// Chunk is the app.asar-relative path, e.g. ".vite/build/index.chunk-XXX.js".
	Chunk string `json:"chunk"`
	// SHA256 is the hex digest of the expected source; a mismatch aborts.
	SHA256 string `json:"sha256"`
	// PreserveNativeGates, when true, keeps Anthropic's native trust gates
	// instead of replacing them with the sandbox's allowlist.
	PreserveNativeGates bool `json:"preserve_native_gates,omitempty"`
	// AllowlistBefore/After rewrite the native host-computer allowlist.
	AllowlistBefore string `json:"allowlist_before,omitempty"`
	AllowlistAfter  string `json:"allowlist_after,omitempty"`
	// GateBefore/GateAfter rewrite the native host-computer gate.
	GateBefore string `json:"gate_before,omitempty"`
	GateAfter  string `json:"gate_after,omitempty"`
	// BrowserGateBefore/After gate the browser-embedded computer use surface.
	BrowserGateBefore string `json:"browser_gate_before,omitempty"`
	BrowserGateAfter  string `json:"browser_gate_after,omitempty"`
}

// BootstrapEntryContract pins the launcher/preload entry chunks for versions
// that ship an explicit bootstrap entry (18.35363.2+).
type BootstrapEntryContract struct {
	Launcher       string `json:"launcher"`
	LauncherSHA256 string `json:"launcher_sha256"`
	Preload        string `json:"preload"`
	PreloadSHA256  string `json:"preload_sha256"`
}

// CoworkPromptContract pins the Cowork prompt-builder module and its ordered
// patches. (bootstrap.cjs transformManagedCoworkPromptSource)
type CoworkPromptContract struct {
	// Chunk is the app.asar-relative path.
	Chunk string `json:"chunk"`
	// SHA256 is the hex digest of the expected original source.
	SHA256 string `json:"sha256"`
	// Patches is the ordered list of before/after source replacements.
	// bootstrap.cjs reads patch.before and patch.after.
	Patches []CoworkPromptPatch `json:"patches"`
}

// CoworkPromptPatch is one ordered before/after source replacement.
type CoworkPromptPatch struct {
	Before string `json:"before"`
	After  string `json:"after"`
}

// SplitSDKChunk names one app.asar-relative chunk with its role and digest.
type SplitSDKChunk struct {
	Role   string `json:"role"`
	Chunk  string `json:"chunk"`
	SHA256 string `json:"sha256"`
}
