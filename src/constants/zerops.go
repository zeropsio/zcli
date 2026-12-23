package constants

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/pkg/errors"

	"github.com/zeropsio/zcli/src/file"
	"github.com/zeropsio/zcli/src/i18n"
)

const (
	DefaultRegionUrl          = "https://api.app-prg1.zerops.io/api/rest/public/region/zcli"
	DefaultRegion             = "api.app-prg1.zerops.io"
	DeviceLoginAppCode        = "zcli"
	ZeropsDir                 = "zerops"
	ZeropsLogFile             = "zerops.log"
	WgConfigFile              = "zerops.conf"
	WgInterfaceName           = "zerops"
	WgTunnelsLockFile         = WgInterfaceName + "-tunnels.lock"
	CliDataFileName           = "cli.data"
	VersionCacheFileName      = "version.cache"
	CliZcliYamlBaseFileName   = ".zcli"
	CliZcliYamlFileName       = CliZcliYamlBaseFileName + ".yml"
	CliDataFilePathEnvVar     = "ZEROPS_CLI_DATA_FILE_PATH"
	CliLogFilePathEnvVar      = "ZEROPS_CLI_LOG_FILE_PATH"
	CliWgConfigPathEnvVar     = "ZEROPS_WG_CONFIG_FILE_PATH"
	CliZcliYamlFilePathEnvVar = "ZEROPS_CLI_YAML_FILE_PATH"
	CliTerminalMode           = "ZEROPS_CLI_TERMINAL_MODE"
	CliTokenEnvVar            = "ZEROPS_TOKEN"
	VersionApiUrlEnvVar       = "ZEROPS_VERSION_API_URL"
	VersionEnvVar             = "ZEROPS_CLI_VERSION"
	ReleasesURLEnvVar         = "ZEROPS_RELEASES_URL"
	ReleasesListURLEnvVar     = "ZEROPS_RELEASES_LIST_URL"
)

// pathReceiver returns one place for a file. The checks of the callers decide whether the place can be used.
type pathReceiver func() (path string, err error)

func CliDataFilePath() (string, os.FileMode, error) {
	return checkReceivers(getDataFilePathsReceivers(), 0600, i18n.UnableToWriteCliData)
}

func LogFilePath() (string, os.FileMode, error) {
	return checkReceivers(getLogFilePathReceivers(), 0666, i18n.UnableToWriteLogFile)
}

func WgConfigFilePath() (string, os.FileMode, error) {
	return checkReceivers(getWgConfigFilePathReceivers(), 0600, i18n.UnableToWriteWgConfigFile)
}

// WgConfigDir is the directory of the zerops VPN's config and of the configs of project tunnels. It is the first place whose config this user can write,
// as WgConfigFilePath decides, found without creating anything. The temp directory is left out unless the environment names it, because any user can put files there.
func WgConfigDir() (string, error) {
	return wgConfigDirOf(wgConfigFilePathReceivers())
}

func wgConfigDirOf(receivers []pathReceiver) (string, error) {
	var errs []string
	for _, receiver := range receivers {
		filePath, err := receiver()
		if err == nil && os.Getenv(CliWgConfigPathEnvVar) == "" && filepath.Dir(filePath) == filepath.Clean(os.TempDir()) {
			continue
		}
		if err == nil {
			err = checkPathWithoutCreating(filePath)
		}
		if err == nil {
			return filepath.Dir(filePath), nil
		}
		errs = append(errs, err.Error())
	}
	return "", errors.New(i18n.T(i18n.UnableToWriteWgConfigFile, "\n"+strings.Join(errs, "\n")+"\n"))
}

// ExistingWgConfigDir is WgConfigDir if it exists. Without it, this user has no VPN of zcli on this computer.
func ExistingWgConfigDir() (string, bool) {
	dir, err := WgConfigDir()
	if err != nil {
		return "", false
	}
	_, err = os.Stat(dir)
	return dir, err == nil
}

// wgConfigFilePathReceivers are the places of the zerops VPN's config. A path in the environment is the only place, so that nothing else is looked at or written.
func wgConfigFilePathReceivers() []pathReceiver {
	if os.Getenv(CliWgConfigPathEnvVar) != "" {
		return []pathReceiver{receiverFromEnv(CliWgConfigPathEnvVar)}
	}
	return getWgConfigFilePathReceivers()
}

func ZcliYamlFilePath() (string, os.FileMode, error) {
	return checkReceivers(getZcliYamlFilePathsReceivers(), 0600, i18n.UnableToWriteCliData)
}

func checkReceivers(pathReceivers []pathReceiver, fileMode os.FileMode, errorText string) (string, os.FileMode, error) {
	errs := make([]string, 0, len(pathReceivers))
	for _, receiver := range pathReceivers {
		filePath, err := receiver()
		if err == nil {
			filePath, err = checkPath(filePath, fileMode)
		}
		if err == nil {
			return filePath, fileMode, nil
		}
		errs = append(errs, err.Error())
	}
	return "", 0, errors.New(i18n.T(errorText, "\n"+strings.Join(errs, "\n")+"\n"))
}

func receiverFromPath(path string) pathReceiver {
	return func() (string, error) {
		return path, nil
	}
}

func receiverFromEnv(envName string) pathReceiver {
	return func() (string, error) {
		env := os.Getenv(envName)
		if env == "" {
			return "", errors.Errorf("env %s is empty", envName)
		}
		return env, nil
	}
}

func receiverFromOsFunc(osFunc func() (string, error), elem ...string) pathReceiver {
	return func() (string, error) {
		dir, err := osFunc()
		if err != nil {
			return "", err
		}
		return filepath.Join(append([]string{dir}, elem...)...), nil
	}
}

func receiverFromOsTemp(elem ...string) pathReceiver {
	return func() (string, error) {
		return filepath.Join(append([]string{os.TempDir()}, elem...)...), nil
	}
}

func checkPath(filePath string, fileMode os.FileMode) (string, error) {
	dir := filepath.Dir(filePath)

	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", err
	}

	f, err := file.Open(filePath, os.O_RDWR|os.O_CREATE, fileMode)
	if err != nil {
		return "", err
	}
	err = f.Close()
	if err != nil {
		return "", err
	}

	return filePath, nil
}

// checkPathWithoutCreating tells whether checkPath would accept the file: an existing file must open for writing, and otherwise the nearest existing directory must take a new file.
func checkPathWithoutCreating(filePath string) error {
	if _, err := os.Lstat(filePath); err == nil {
		f, err := os.OpenFile(filePath, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		return f.Close()
	}
	dir := filepath.Dir(filePath)
	for {
		if _, err := os.Stat(dir); err == nil || filepath.Dir(dir) == dir {
			break
		}
		dir = filepath.Dir(dir)
	}
	f, err := os.CreateTemp(dir, ".zcli-*")
	if err != nil {
		return err
	}
	_ = f.Close()
	return os.Remove(f.Name())
}
