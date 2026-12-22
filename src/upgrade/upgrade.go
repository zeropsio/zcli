package upgrade

import (
	"bytes"
	"context"
	"crypto"
	_ "crypto/sha256" // register SHA-256 for selfupdate.Apply
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/minio/selfupdate"
	"github.com/pkg/errors"
	"golang.org/x/mod/semver"

	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/httpClient"
)

const (
	checksumsName          = "checksums.txt"
	defaultDownloadTimeout = 2 * time.Minute
	// get.zerops.io mirrors the releases since v1.0.47. GitHub is the fallback
	// for older releases and for outages of the mirror.
	defaultReleasesURL  = "https://get.zerops.io/zcli/releases/download/%s/%s"
	fallbackReleasesURL = "https://github.com/zeropsio/zcli/releases/download/%s/%s"
	// The mirror uses the same path and JSON format as the GitHub API.
	defaultReleasesListURL  = "https://get.zerops.io/repos/zeropsio/zcli/releases?per_page=100"
	fallbackReleasesListURL = "https://api.github.com/repos/zeropsio/zcli/releases?per_page=100"
	// firstSelfUpgradableTag is the earliest release whose assets include a
	// checksums.txt. Older tags can't be fetched/verified by Apply, so the
	// upgrade command refuses them and points users at install.sh instead.
	firstSelfUpgradableTag = "v1.1.0"
	// mirrorAnswerTimeout limits the small requests to the mirror. If the mirror
	// is down, most of downloadTimeout remains for the download from GitHub.
	mirrorAnswerTimeout = 10 * time.Second
)

// Upgrader bundles the per-binary state and dependencies the upgrade flow
// needs: the running binary's version, the release-asset URL template, and
// the binary-swap implementation. Production callers get the real selfupdate
// path via NewUpgrader. Tests construct their own with stubs (httptest URL,
// recording apply func, custom current) instead of mutating package globals.
type Upgrader struct {
	current     string
	channel     string
	apply       func(io.Reader, selfupdate.Options) error
	releasesURL string
	// fallbackURL is used if a request to releasesURL fails. Empty means no fallback.
	fallbackURL     string
	releasesListURL string
	// fallbackListURL is used if a request to releasesListURL fails. Empty means no fallback.
	fallbackListURL string
	downloadTimeout time.Duration
}

// NewUpgrader builds the production Upgrader. The current version comes from
// the ldflag-stamped `version` var, but an env override (VersionEnvVar) wins
// when set - tests in other packages use that to inject without poking
// package state, mirroring how VersionApiUrlEnvVar overrides the API URL.
// releasesURL has the same kind of env override (ReleasesURLEnvVar) so the
// cmd integration tests can point it at httptest. An override disables the fallback.
// The channel is read straight from the ldflag-stamped `channel` var; no
// env override since the only callers that need to vary it are same-package
// tests that construct an Upgrader literal directly.
func NewUpgrader() Upgrader {
	current := version
	if v := os.Getenv(constants.VersionEnvVar); v != "" {
		current = v
	}
	releasesURL, fallbackURL := defaultReleasesURL, fallbackReleasesURL
	if u := os.Getenv(constants.ReleasesURLEnvVar); u != "" {
		releasesURL, fallbackURL = u, ""
	}
	releasesListURL, fallbackListURL := defaultReleasesListURL, fallbackReleasesListURL
	if u := os.Getenv(constants.ReleasesListURLEnvVar); u != "" {
		releasesListURL, fallbackListURL = u, ""
	}
	return Upgrader{
		current:         current,
		channel:         channel,
		apply:           selfupdate.Apply,
		releasesURL:     releasesURL,
		fallbackURL:     fallbackURL,
		releasesListURL: releasesListURL,
		fallbackListURL: fallbackListURL,
		downloadTimeout: defaultDownloadTimeout,
	}
}

func (u Upgrader) Current() string { return u.current }

// Release describes one entry in the releases-list, surfaced by the
// --pick-version selector. SelfUpgradable and Prerelease are precomputed
// so callers don't recompute per row.
type Release struct {
	Tag            string
	SelfUpgradable bool
	Prerelease     bool
}

// AvailableReleases fetches the release list from the mirror, or from GitHub if
// the mirror request fails. If ReleasesListURLEnvVar is set, only that URL is used.
// Drafts and non-semver tags are always dropped; prereleases (either flagged by
// GitHub or carrying a semver prerelease component like `-rc.1`) are dropped
// unless includePrerelease is set. Order follows the
// API's response (newest first as of writing).
func (u Upgrader) AvailableReleases(ctx context.Context, includePrerelease bool) ([]Release, error) {
	entries, err := fetchReleasesList(ctx, u.releasesListURL)
	if err != nil && u.fallbackListURL != "" {
		entries, err = fetchReleasesList(ctx, u.fallbackListURL)
	}
	if err != nil {
		return nil, err
	}
	out := make([]Release, 0, len(entries))
	for _, e := range entries {
		if e.Draft || !semver.IsValid(e.TagName) {
			continue
		}
		pre := e.Prerelease || semver.Prerelease(e.TagName) != ""
		if pre && !includePrerelease {
			continue
		}
		out = append(out, Release{
			Tag:            e.TagName,
			SelfUpgradable: semver.Compare(e.TagName, firstSelfUpgradableTag) >= 0,
			Prerelease:     pre,
		})
	}
	return out, nil
}

type releasesListEntry struct {
	TagName    string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
}

func fetchReleasesList(ctx context.Context, url string) ([]releasesListEntry, error) {
	client := httpClient.New(ctx, httpClient.Config{HttpTimeout: 10 * time.Second})
	resp, err := client.Get(ctx, url)
	if err != nil {
		return nil, errors.Wrap(err, "fetch releases list")
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Errorf("fetch releases list: status %d", resp.StatusCode)
	}
	var entries []releasesListEntry
	if err := json.Unmarshal(resp.Body, &entries); err != nil {
		return nil, errors.Wrap(err, "decode releases list")
	}
	return entries, nil
}

// LatestTag returns the latest known release tag.
//   - noCache=false reads the on-disk cache (populated by background
//     RefreshCacheIfStale) and returns "" when missing - never calls the
//     network and never errors.
//   - noCache=true hits the version API directly, writes the result to
//     the cache, and returns it. Errors surface to the caller.
func (u Upgrader) LatestTag(ctx context.Context, noCache bool) (string, error) {
	if !noCache {
		resp := loadCached()
		if resp == nil {
			return "", nil
		}
		return resp.TagName, nil
	}
	resp, err := fetchFromNetwork(ctx)
	if err != nil {
		return "", err
	}
	_ = writeCacheEntry(resp)
	return resp.TagName, nil
}

// WithDownloadTimeout returns a copy of u that uses d as the overall
// timeout for both checksums and binary fetch in Apply.
func (u Upgrader) WithDownloadTimeout(d time.Duration) Upgrader {
	u.downloadTimeout = d
	return u
}

type Options struct {
	// TargetVersion is the release tag to install (e.g. "v0.9.0"). Empty
	// means the latest known release.
	TargetVersion string
	// NoCache forces PlanUpgrade to bypass the on-disk version cache when
	// resolving "latest". Has no effect when TargetVersion is set.
	NoCache bool
}

type Plan struct {
	current string
	target  string
}

func (p Plan) Current() string { return p.current }
func (p Plan) Target() string  { return p.target }

// InstallScriptHint formats the install.sh fallback message for a tag that
// predates firstSelfUpgradableTag. Exported so cmd code can render it as a
// warning when the user picked such a tag via --pick-version, alongside
// its automatic use in Plan.RequireSelfUpgradable below.
func InstallScriptHint(tag string) string {
	return fmt.Sprintf(
		"%s predates self-upgrade support (added in %s). Install older releases via install.sh:\n  curl -fsSL https://zerops.io/zcli/install.sh | sh -s -- %s",
		tag, firstSelfUpgradableTag, tag,
	)
}

// RequireSelfUpgradable returns an error when target predates the first
// release that shipped checksums.txt (firstSelfUpgradableTag). Apply would
// otherwise fail mid-way at the checksums fetch; this surfaces the right
// remediation up front. Non-semver targets (shouldn't happen in practice
// since target comes from a tag) pass through.
func (p Plan) RequireSelfUpgradable() error {
	if !semver.IsValid(p.target) {
		return nil
	}
	if semver.Compare(p.target, firstSelfUpgradableTag) >= 0 {
		return nil
	}
	return errors.New(InstallScriptHint(p.target))
}

// NeedsUpgrade reports whether the upgrade command should proceed. Semantics
// differ from isUpdateAvailable (which gates the passive "newer available"
// warning): here the user explicitly asked to upgrade, so we only refuse when
// we can prove current is at or past target. A non-semver current (e.g.
// "local" dev build) against a real semver target still counts as needing the
// upgrade, since we can't prove otherwise and offering the released binary is
// the helpful default. semver.Compare ignores build metadata, so a local
// build stamped as `vX.Y.Z+N.gHASH` ties with the released `vX.Y.Z` and is
// reported as up to date.
func (p Plan) NeedsUpgrade() bool {
	if !semver.IsValid(p.target) {
		return false
	}
	if !semver.IsValid(p.current) {
		return true
	}
	return semver.Compare(p.current, p.target) < 0
}

// PlanUpgrade resolves the upgrade target. When the user pinned a version
// (opts.TargetVersion != ""), it's verified via a HEAD on the platform
// binary URL so typos surface up front instead of mid-Apply.
// Verification is skipped when u.releasesURL is empty (same-package tests
// construct bare Upgrader literals and don't exercise this path).
func (u Upgrader) PlanUpgrade(ctx context.Context, opts Options) (Plan, error) {
	target := opts.TargetVersion
	if target == "" {
		resp, err := u.fetchLatest(ctx, opts.NoCache)
		if err != nil {
			return Plan{}, errors.Wrap(err, "resolve latest version")
		}
		target = resp.TagName
	} else if u.releasesURL != "" {
		if err := u.verifyTagExists(ctx, target); err != nil {
			return Plan{}, err
		}
	}
	return Plan{current: u.current, target: target}, nil
}

// fetchLatest resolves the latest release tag, honoring noCache: when set,
// the on-disk cache is skipped (but updated on success); otherwise the
// cache-first fetch path is used.
func (u Upgrader) fetchLatest(ctx context.Context, noCache bool) (*apiResponse, error) {
	if !noCache {
		return fetch(ctx)
	}
	resp, err := fetchFromNetwork(ctx)
	if err != nil {
		return nil, err
	}
	_ = writeCacheEntry(resp)
	return resp, nil
}

// verifyTagExists checks that the platform binary of tag exists on the mirror,
// or on the fallback if the mirror check fails.
func (u Upgrader) verifyTagExists(ctx context.Context, tag string) error {
	if u.fallbackURL != "" {
		mirrorCtx, cancel := context.WithTimeout(ctx, mirrorAnswerTimeout)
		defer cancel()
		if err := verifyAssetExists(mirrorCtx, fmt.Sprintf(u.releasesURL, tag, assetName()), tag); err == nil {
			return nil
		}
		return verifyAssetExists(ctx, fmt.Sprintf(u.fallbackURL, tag, assetName()), tag)
	}
	return verifyAssetExists(ctx, fmt.Sprintf(u.releasesURL, tag, assetName()), tag)
}

// verifyAssetExists HEADs url, which is the platform binary of tag. A 404 means the
// release doesn't exist; any other non-success status is surfaced as a
// lookup error so the user can retry. Uses net/http directly because the
// repo's httpClient wrapper has no HEAD and would otherwise pull the whole
// ~30MB binary down just to check existence.
func verifyAssetExists(ctx context.Context, url, tag string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, url, nil)
	if err != nil {
		return errors.Wrapf(err, "verify release %s", tag)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return errors.Wrapf(err, "verify release %s", tag)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return errors.Errorf("release %s does not exist", tag)
	}
	if resp.StatusCode >= 400 {
		return errors.Errorf("verify release %s: status %d", tag, resp.StatusCode)
	}
	return nil
}

// RequireSelfUpdatable returns an error when the running binary was installed
// through a package manager and shouldn't be replaced in place. Callers
// should run this before calling Apply.
func (u Upgrader) RequireSelfUpdatable() error {
	if method := u.Detect(); method.IsPackageManager() {
		return errors.Errorf("zcli was installed via %s; %s", method, method.Hint())
	}
	return nil
}

// Apply downloads the target binary, verifies its sha256 against the
// release's checksums.txt, and atomically swaps the running binary.
func (u Upgrader) Apply(ctx context.Context, plan Plan) error {
	if u.downloadTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, u.downloadTimeout)
		defer cancel()
	}

	expected, binary, err := u.download(ctx, plan.target)
	if err != nil {
		return err
	}

	if err := u.apply(bytes.NewReader(binary), selfupdate.Options{
		Checksum: expected,
		Hash:     crypto.SHA256,
	}); err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "permission denied") {
			return errors.New("permission denied; re-run as `sudo zcli upgrade`")
		}
		return errors.Wrap(err, "apply update")
	}
	return nil
}

// download returns the platform binary of tag and its expected sha256. If either
// file fails to download from the mirror, both are downloaded from the fallback.
func (u Upgrader) download(ctx context.Context, tag string) (checksum, binary []byte, err error) {
	if u.fallbackURL == "" {
		return u.downloadFrom(ctx, u.releasesURL, tag, 0)
	}
	checksum, binary, err = u.downloadFrom(ctx, u.releasesURL, tag, mirrorAnswerTimeout)
	if err == nil {
		return checksum, binary, nil
	}
	return u.downloadFrom(ctx, u.fallbackURL, tag, 0)
}

// downloadFrom fetches checksums.txt and the platform binary of tag from
// releasesURL. A non-zero answerTimeout limits the checksums.txt request.
func (u Upgrader) downloadFrom(ctx context.Context, releasesURL, tag string, answerTimeout time.Duration) (checksum, binary []byte, err error) {
	checksumsCtx := ctx
	if answerTimeout > 0 {
		var cancel context.CancelFunc
		checksumsCtx, cancel = context.WithTimeout(ctx, answerTimeout)
		defer cancel()
	}
	asset := assetName()
	checksumsBody, err := u.httpGet(checksumsCtx, fmt.Sprintf(releasesURL, tag, checksumsName))
	if err != nil {
		return nil, nil, errors.Wrap(err, "fetch checksums.txt")
	}
	checksum, err = parseChecksum(string(checksumsBody), asset)
	if err != nil {
		return nil, nil, err
	}
	binary, err = u.httpGet(ctx, fmt.Sprintf(releasesURL, tag, asset))
	if err != nil {
		return nil, nil, errors.Wrap(err, "download binary")
	}
	return checksum, binary, nil
}

// assetName returns the release asset filename for the current platform.
func assetName() string {
	return assetNameFor(runtime.GOOS, runtime.GOARCH)
}

// assetNameFor matches the naming in .github/workflows/release.yml:
// linux/amd64, linux/i386 (GOARCH=386), darwin/amd64, darwin/arm64,
// windows/amd64 (named "win-x64.exe").
func assetNameFor(goos, goarch string) string {
	switch {
	case goos == "windows":
		return "zcli-win-x64.exe"
	case goarch == "386":
		return fmt.Sprintf("zcli-%s-i386", goos)
	default:
		return fmt.Sprintf("zcli-%s-%s", goos, goarch)
	}
}

// parseChecksum extracts the sha256 hex for asset out of a sha256sum-style
// body (lines of "<hex>  <name>" or "<hex> *<name>").
func parseChecksum(body, asset string) ([]byte, error) {
	for _, line := range strings.Split(body, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) != 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == asset {
			return hex.DecodeString(fields[0])
		}
	}
	return nil, errors.Errorf("asset %s not listed in %s", asset, checksumsName)
}

func (u Upgrader) httpGet(ctx context.Context, url string) ([]byte, error) {
	client := httpClient.New(ctx, httpClient.Config{HttpTimeout: u.downloadTimeout})
	resp, err := client.Get(ctx, url)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, errors.Errorf("%s: status %d", url, resp.StatusCode)
	}
	return resp.Body, nil
}
