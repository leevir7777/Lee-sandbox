package sbx

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed all:extensions
var extensions embed.FS

// Engine is a fingerprint browser engine installed under browser-engines.
type Engine struct {
	Name         string // fingerprint-chromium
	Version      string // 148.0.7778.215
	Brand        string // Chrome
	BrandVersion string // 148
	Source       string // adryfish/fingerprint-chromium
	Exe          string // chrome.exe
}

// FindEngine locates the newest installed fingerprint-chromium engine.
func FindEngine(p Paths) (*Engine, error) {
	root := filepath.Join(p.BrowserEnginesDir(), "fingerprint-chromium")
	versions, err := os.ReadDir(root)
	if err != nil {
		return nil, fmt.Errorf("sbx: no browser engine under %s", root)
	}
	var found *Engine
	for i := len(versions) - 1; i >= 0; i-- {
		v := versions[i]
		if !v.IsDir() {
			continue
		}
		exe := findFile(filepath.Join(root, v.Name()), "chrome.exe")
		if exe == "" {
			continue
		}
		major, _, _ := strings.Cut(v.Name(), ".")
		found = &Engine{Name: "fingerprint-chromium", Version: v.Name(), Brand: "Chrome", BrandVersion: major, Source: "adryfish/fingerprint-chromium", Exe: exe}
		break
	}
	if found == nil {
		return nil, fmt.Errorf("sbx: no browser engine under %s", root)
	}
	return found, nil
}

func findFile(dir, name string) string {
	var hit string
	filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if hit == "" && err == nil && !d.IsDir() && strings.EqualFold(d.Name(), name) {
			hit = path
		}
		return nil
	})
	return hit
}

// InstallExtensions copies the two sandbox extensions into the browser
// directory of a sandbox: the fingerprint guard and the Claude session login.
func InstallExtensions(dir string) error {
	for _, name := range []string{"fingerprint-guard-extension", "claude-session-login-extension"} {
		root := "extensions/" + name
		err := fs.WalkDir(extensions, root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			target := filepath.Join(dir, strings.TrimPrefix(filepath.FromSlash(path), "extensions"+string(filepath.Separator)))
			if d.IsDir() {
				return os.MkdirAll(target, 0o755)
			}
			data, err := extensions.ReadFile(path)
			if err != nil {
				return err
			}
			return os.WriteFile(target, data, 0o644)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// fingerprintProfile is the "profile" object of fingerprint.json. It is the
// identity the browser presents: engine, egress, identity, device, network,
// permissions and the fingerprint surfaces.
type fingerprintProfile struct {
	SchemaVersion       int                `json:"schema_version"`
	Enabled             bool               `json:"enabled"`
	ProfileID           string             `json:"profile_id"`
	Engine              engineInfo         `json:"engine"`
	Egress              egressInfo         `json:"egress"`
	Identity            identityInfo       `json:"identity"`
	Device              deviceInfo         `json:"device"`
	Network             networkInfo        `json:"network"`
	Permissions         map[string]string  `json:"permissions"`
	Geolocation         geolocationInfo    `json:"geolocation"`
	FingerprintSurfaces map[string]string  `json:"fingerprint_surfaces"`
	Storage             storageInfo        `json:"storage"`
	Directories         directoriesInfo    `json:"directories"`
	UploadSanitization  uploadSanitization `json:"upload_sanitization"`
	UpdatedAt           string             `json:"updated_at"`
}

type engineInfo struct {
	Name            string `json:"name"`
	Version         string `json:"version"`
	Brand           string `json:"brand"`
	BrandVersion    string `json:"brand_version"`
	Source          string `json:"source"`
	UserAgentPolicy string `json:"user_agent_policy"`
	TLSPolicy       string `json:"tls_policy"`
}

type egressInfo struct {
	ProxyConfigHash   string `json:"proxy_config_hash"`
	Country           string `json:"country"`
	CountryCode       string `json:"country_code"`
	Region            string `json:"region"`
	City              string `json:"city"`
	Timezone          string `json:"timezone"`
	RecommendedLocale string `json:"recommended_locale"`
	ASN               string `json:"asn"`
	Organization      string `json:"organization"`
	CheckedAt         string `json:"checked_at"`
}

type identityInfo struct {
	Platform        string   `json:"platform"`
	Locale          string   `json:"locale"`
	Language        string   `json:"language"`
	Languages       []string `json:"languages"`
	AcceptLanguages string   `json:"accept_languages"`
	Timezone        string   `json:"timezone"`
	FingerprintSeed string   `json:"fingerprint_seed"`
}

type deviceInfo struct {
	HardwareConcurrency int     `json:"hardware_concurrency"`
	DeviceMemoryGB      float64 `json:"device_memory_gb"`
	ScreenWidth         int     `json:"screen_width"`
	ScreenHeight        int     `json:"screen_height"`
	ViewportWidth       int     `json:"viewport_width"`
	ViewportHeight      int     `json:"viewport_height"`
	AvailWidth          int     `json:"avail_width"`
	AvailHeight         int     `json:"avail_height"`
	OuterWidth          int     `json:"outer_width"`
	OuterHeight         int     `json:"outer_height"`
	DeviceScaleFactor   float64 `json:"device_scale_factor"`
	ColorDepth          int     `json:"color_depth"`
	PixelDepth          int     `json:"pixel_depth"`
	TouchSupport        bool    `json:"touch_support"`
}

type networkInfo struct {
	ProxyMode              string `json:"proxy_mode"`
	ProxyURL               string `json:"proxy_url"`
	DisableWebRTCNonProxy  bool   `json:"disable_webrtc_non_proxy"`
	DisableQUIC            bool   `json:"disable_quic"`
	DisableLocalNetworkAPI bool   `json:"disable_local_network_api"`
	DNSPolicy              string `json:"dns_policy"`
	DoHMode                string `json:"doh_mode"`
	HostResolverRules      string `json:"host_resolver_rules"`
}

type geolocationInfo struct {
	Mode      string `json:"mode"`
	AccuracyM int    `json:"accuracy_m"`
}

type storageInfo struct {
	ResetOnEgressChange bool   `json:"reset_on_egress_change"`
	ProfileDirectory    string `json:"profile_directory"`
	PromptForDownload   bool   `json:"prompt_for_download"`
	CookiesPolicy       string `json:"cookies_policy"`
}

type directoriesInfo struct {
	ProfileDir       string `json:"profile_dir"`
	DownloadDir      string `json:"download_dir"`
	UploadStagingDir string `json:"upload_staging_dir"`
}

type uploadSanitization struct {
	Enabled             bool     `json:"enabled"`
	StripImageEXIF      bool     `json:"strip_image_exif"`
	StripPDFMetadata    bool     `json:"strip_pdf_metadata"`
	StripOfficeMetadata bool     `json:"strip_office_metadata"`
	NormalizeFilenames  bool     `json:"normalize_filenames"`
	BlockedExtensions   []string `json:"blocked_extensions"`
	AllowedStagingOnly  bool     `json:"allowed_staging_only"`
}

// fingerprintFile is the shape of fingerprint.json.
type fingerprintFile struct {
	AcceptLanguages          string             `json:"accept_languages"`
	Args                     []string           `json:"args"`
	BrowserPath              string             `json:"browser_path"`
	DownloadsDir             string             `json:"downloads_dir"`
	ExtensionDir             string             `json:"extension_dir"`
	FingerprintPlatform      string             `json:"fingerprint_platform"`
	FingerprintSeed          string             `json:"fingerprint_seed"`
	Language                 string             `json:"language"`
	Locale                   string             `json:"locale"`
	Profile                  fingerprintProfile `json:"profile"`
	ProfileDir               string             `json:"profile_dir"`
	Proxy                    string             `json:"proxy"`
	SessionLoginExtensionDir string             `json:"session_login_extension_dir"`
	Timezone                 string             `json:"timezone"`
	UpdatedAt                string             `json:"updated_at"`
	UploadStagingDir         string             `json:"upload_staging_dir"`
	WebRTCPolicy             string             `json:"webrtc_policy"`
}

// LaunchURLs are the pages a sandbox's browser opens with. They show the egress
// address, so the user sees at once which exit the sandbox has.
var LaunchURLs = []string{"https://ip.me/", "https://ipcheck.ing/"}

// Window size of the sandbox browser, as Code Sandbox opens it.
const (
	windowWidth  = 1321
	windowHeight = 880
)

// buildFingerprintArgs is the command line of the sandbox browser, the same
// switches in the same order as Code Sandbox's.
func buildFingerprintArgs(dir, profileDir string, debugPort int, proxyURL, seed string, engine *Engine) []string {
	guard := filepath.Join(dir, "fingerprint-guard-extension")
	login := filepath.Join(dir, "claude-session-login-extension")
	args := []string{
		"--fingerprint=" + seed,
		"--fingerprint-platform=windows",
		"--fingerprint-brand=" + engine.Brand,
		"--fingerprint-brand-version=" + engine.BrandVersion,
		"--fingerprint-hardware-concurrency=12",
		"--user-data-dir=" + profileDir,
		"--profile-directory=Default",
		"--new-window",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-mode",
		"--hide-crash-restore-bubble",
		"--disable-background-networking",
		"--disable-sync",
		"--metrics-recording-only",
		"--password-store=basic",
		"--use-mock-keychain",
		"--install-autogenerated-theme=22,163,74",
		"--disable-extensions-except=" + guard + "," + login,
		"--load-extension=" + guard + "," + login,
		fmt.Sprintf("--window-size=%d,%d", windowWidth, windowHeight),
		"--proxy-server=" + proxyURL,
		"--remote-debugging-port=" + strconv.Itoa(debugPort),
		"--disable-non-proxied-udp",
		"--force-webrtc-ip-handling-policy=disable_non_proxied_udp",
		"--disable-quic",
		"--disable-features=DirectSockets",
	}
	return append(args, LaunchURLs...)
}

// browserLanguage maps a guest locale such as en_US.UTF-8 to the language tag
// and Accept-Language the browser presents.
func browserLanguage(locale string) (lang, accept string) {
	lang = strings.SplitN(locale, ".", 2)[0]
	if lang == "" {
		lang = "en-US"
	}
	base, _, _ := strings.Cut(lang, "-")
	return lang, lang + "," + base
}

// WriteFingerprint renders fingerprint.json for a sandbox and returns the
// browser command line it describes.
func WriteFingerprint(p Paths, sb *Sandbox, ports Ports, engine *Engine, egress *Egress) (args []string, err error) {
	dir := p.BrowserDir(sb.ID)
	for _, d := range []string{dir, filepath.Join(dir, "fingerprint-profile"), filepath.Join(dir, "Downloads"), filepath.Join(dir, "Uploads"), filepath.Join(dir, "bypass")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	if err := InstallExtensions(dir); err != nil {
		return nil, err
	}
	lang, accept := browserLanguage(sb.Locale)
	proxyURL := fmt.Sprintf("socks5://127.0.0.1:%d", ports.BrowserSocks)
	profileDir := filepath.Join(dir, "fingerprint-profile")
	var hash string
	if egress != nil {
		sum := sha256.Sum256([]byte(egress.ProxyConfigJSON))
		hash = fmt.Sprintf("%x", sum)
	}
	ts := now()
	fp := fingerprintFile{
		AcceptLanguages:          accept,
		BrowserPath:              engine.Exe,
		DownloadsDir:             filepath.Join(dir, "Downloads"),
		ExtensionDir:             filepath.Join(dir, "fingerprint-guard-extension"),
		FingerprintPlatform:      "windows",
		FingerprintSeed:          sb.FingerprintSeed,
		Language:                 lang,
		Locale:                   sb.Locale,
		ProfileDir:               profileDir,
		Proxy:                    proxyURL,
		SessionLoginExtensionDir: filepath.Join(dir, "claude-session-login-extension"),
		Timezone:                 sb.Timezone,
		UpdatedAt:                ts,
		UploadStagingDir:         filepath.Join(dir, "Uploads"),
		WebRTCPolicy:             "disable_non_proxied_udp",
	}
	fp.Args = buildFingerprintArgs(dir, profileDir, ports.Debug, proxyURL, sb.FingerprintSeed, engine)
	fp.Profile = fingerprintProfile{
		SchemaVersion:       1,
		Enabled:             true,
		ProfileID:           "brp-" + strings.TrimPrefix(sb.ID, "sbx_"),
		Engine:              engineInfo{engine.Name, engine.Version, engine.Brand, engine.BrandVersion, engine.Source, "engine-consistent", "chromium-engine-consistent"},
		Egress:              egressInfo{ProxyConfigHash: hash, Timezone: sb.Timezone, RecommendedLocale: sb.Locale, CheckedAt: ts},
		Identity:            identityInfo{"windows", sb.Locale, lang, []string{lang, strings.SplitN(lang, "-", 2)[0]}, accept, sb.Timezone, sb.FingerprintSeed},
		Device:              deviceInfo{12, 8, 1920, 1080, windowWidth - 11, windowHeight - 94, 1920, 1033, windowWidth, windowHeight, 1.75, 24, 24, false},
		Network:             networkInfo{"sandbox-singbox", proxyURL, true, true, true, "singbox", "off", ""},
		Permissions:         map[string]string{"geolocation": "deny", "notifications": "ask", "camera": "ask", "microphone": "ask", "midi": "ask", "clipboard": "ask", "usb": "ask", "serial": "ask", "bluetooth": "ask", "sensors": "ask"},
		Geolocation:         geolocationInfo{"coarse-egress-city", 25000},
		FingerprintSurfaces: map[string]string{"canvas": "seeded", "audio": "seeded", "webgl": "seeded", "webgpu": "disabled", "fonts": "seeded-no-cjk-enumeration", "client_rects": "seeded", "plugins": "fixed", "media_devices": "permission-gated"},
		Storage:             storageInfo{true, "fingerprint-profile", true, "profile-isolated"},
		Directories:         directoriesInfo{profileDir, filepath.Join(dir, "Downloads"), filepath.Join(dir, "Uploads")},
		UploadSanitization:  uploadSanitization{true, true, true, true, true, []string{".lnk", ".url", ".webloc"}, true},
		UpdatedAt:           ts,
	}
	data, _ := json.MarshalIndent(fp, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "fingerprint.json"), append(data, '\n'), 0o600); err != nil {
		return nil, err
	}
	// The state database keeps the profile object, not the launch record.
	sb.BrowserProfileJSON = jsonText(fp.Profile)
	return fp.Args, nil
}

// Browser is a running sandbox browser.
type Browser struct {
	cmd   *exec.Cmd
	Ports Ports
}

// LaunchBrowser starts the sandbox browser on a rendered command line. The
// browser's output goes to browser.log in workDir.
func LaunchBrowser(ctx context.Context, engine *Engine, args []string, ports Ports, workDir string) (*Browser, error) {
	cmd := exec.Command(engine.Exe, args...)
	cmd.Dir = filepath.Dir(engine.Exe)
	cmd.SysProcAttr = hideWindow()
	logf, err := os.OpenFile(filepath.Join(workDir, "browser.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err == nil {
		cmd.Stdout, cmd.Stderr = logf, logf
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("sbx: start browser: %w", err)
	}
	if logf != nil {
		logf.Close()
	}
	b := &Browser{cmd: cmd, Ports: ports}
	deadline := time.Now().Add(30 * time.Second)
	for !portsOpen(ports.Debug) {
		if ctx.Err() != nil || time.Now().After(deadline) {
			cmd.Process.Kill()
			return nil, errors.New("sbx: browser did not open its debugging port")
		}
		time.Sleep(300 * time.Millisecond)
	}
	return b, nil
}

// Stop ends the browser.
func (b *Browser) Stop() {
	if b != nil && b.cmd.Process != nil {
		b.cmd.Process.Kill()
		b.cmd.Wait()
	}
}

// browserAlreadyOpen reports whether a browser already listens on the
// sandbox's debugging port.
func browserAlreadyOpen(ports Ports) bool { return portsOpen(ports.Debug) }
