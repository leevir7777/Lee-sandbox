package claudeinject

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
)

// Contracts holds the versioned Claude Desktop contracts extracted byte-for-byte
// from Code Sandbox's launcher. Each file is a top-level JSON object:
//
//	{ version, cowork_local_protocol, force_local_feature_key, cli_version,
//	  sdk{...}, platforms{ darwin{...}, windows{...} } }
//
// Do NOT edit these files: they are the authoritative contract Code Sandbox
// ships, and drift here breaks injection (exit 79) rather than degrading
// silently.
//
//go:embed assets/desktop-contract-*.json
var Contracts embed.FS

// PlatformDesktopVersion is the default Claude Desktop version the split SDK
// pins when split_sdk.desktopVersion is absent: 4.23118.1.
const PlatformDesktopVersion = "4.23118.1"

// VersionedContract is the top-level JSON object of one shipped contract file.
type VersionedContract struct {
	Version              string                       `json:"version"`
	CoworkLocalProtocol  int                          `json:"cowork_local_protocol,omitempty"`
	ForceLocalFeatureKey string                       `json:"force_local_feature_key,omitempty"`
	CLIVersion           string                       `json:"cli_version,omitempty"`
	SDK                  *SDKContract                 `json:"sdk,omitempty"`
	Platforms            map[string]*PlatformContract `json:"platforms"`
}

// SDKContract is the split SDK descriptor for a contract version.
type SDKContract struct {
	Version                   string            `json:"version"`
	CDNNamespace              string            `json:"cdn_namespace,omitempty"`
	DevelopmentReleaseVersion string            `json:"development_release_version,omitempty"`
	Platforms                 map[string]string `json:"platforms,omitempty"`
	ExpandedSHA256            map[string]string `json:"expanded_sha256,omitempty"`
	ExpandedBytes             map[string]int64  `json:"expanded_bytes,omitempty"`
}

// PlatformContract is the per-platform view of a contract. It is what the
// launcher flattens into profile.desktop_contract for the host platform.
type PlatformContract struct {
	MainChunk                string                    `json:"main_chunk"`
	MainChunkSHA256          string                    `json:"main_chunk_sha256"`
	TranscriptChunk          string                    `json:"transcript_chunk"`
	TranscriptChunkSHA256    string                    `json:"transcript_chunk_sha256"`
	CodeSessionChunk         string                    `json:"code_session_chunk"`
	CodeSessionChunkSHA256   string                    `json:"code_session_chunk_sha256"`
	SourceAsarSHA256         string                    `json:"source_asar_sha256"`
	TranscriptResolverExport string                    `json:"transcript_resolver_export"`
	AccountAPI               *AccountAPIContract       `json:"account_api"`
	RemoteController         *RemoteControllerContract `json:"remote_controller"`
	HostComputer             *HostComputerContract     `json:"host_computer"`
	BootstrapRefreshBefore   string                    `json:"bootstrap_refresh_before"`
	BootstrapEntry           *BootstrapEntryContract   `json:"bootstrap_entry"`
	CoworkPrompt             *CoworkPromptContract     `json:"cowork_prompt"`
	SplitSDKChunks           []SplitSDKChunk           `json:"split_sdk_chunks"`
	// PackageVersion and Executables are the Windows install manifest fields.
	PackageVersion string   `json:"package_version,omitempty"`
	Executables    []string `json:"executables,omitempty"`
}

// LoadContract reads a shipped contract JSON by version (e.g. "4.23118.1").
func LoadContract(version string) (*VersionedContract, error) {
	name := "assets/desktop-contract-" + version + ".json"
	b, err := fs.ReadFile(Contracts, name)
	if err != nil {
		return nil, fmt.Errorf("contract %s not shipped: %w", version, err)
	}
	var c VersionedContract
	if err := json.Unmarshal(b, &c); err != nil {
		return nil, fmt.Errorf("parse contract %s: %w", version, err)
	}
	return &c, nil
}

// ContractVersions returns the shipped contract versions, sorted.
func ContractVersions() []string {
	entries, err := fs.ReadDir(Contracts, "assets")
	if err != nil {
		return nil
	}
	var versions []string
	for _, e := range entries {
		name := e.Name()
		if len(name) > len("desktop-contract-") && len(name) >= len(".json") &&
			name[len(name)-5:] == ".json" {
			versions = append(versions, name[len("desktop-contract-"):len(name)-len(".json")])
		}
	}
	return versions
}

// Flatten produces the single-platform DesktopContract for the host platform,
// exactly as Code Sandbox's launcher does: it copies platforms[hostPlatform]
// and merges the top-level force_local_feature_key.
func (c *VersionedContract) Flatten(hostPlatform string) (*DesktopContract, error) {
	plat, ok := c.Platforms[hostPlatform]
	if !ok {
		return nil, fmt.Errorf("contract %s has no %s platform", c.Version, hostPlatform)
	}
	contract := &DesktopContract{
		MainChunk:                plat.MainChunk,
		MainChunkSHA256:          plat.MainChunkSHA256,
		TranscriptChunk:          plat.TranscriptChunk,
		TranscriptChunkSHA256:    plat.TranscriptChunkSHA256,
		CodeSessionChunk:         plat.CodeSessionChunk,
		CodeSessionChunkSHA256:   plat.CodeSessionChunkSHA256,
		SourceAsarSHA256:         plat.SourceAsarSHA256,
		TranscriptResolverExport: plat.TranscriptResolverExport,
		AccountAPI:               plat.AccountAPI,
		RemoteController:         plat.RemoteController,
		HostComputer:             plat.HostComputer,
		BootstrapRefreshBefore:   plat.BootstrapRefreshBefore,
		BootstrapEntry:           plat.BootstrapEntry,
		CoworkPrompt:             plat.CoworkPrompt,
		SplitSDKChunks:           plat.SplitSDKChunks,
		ForceLocalFeatureKey:     c.ForceLocalFeatureKey,
	}
	return contract, nil
}
