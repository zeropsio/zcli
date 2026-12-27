package flagParams

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
	"github.com/zeropsio/zcli/src/constants"
)

type ParamsReader interface {
	IsSet(name string) bool
	OnCommandLine(name string) bool

	GetString(name string) string
	GetStringSlice(name string) []string
	GetInt(name string) int
	GetBool(name string) bool
	GetLocalZCliYamlFileName() (string, bool)
}

var _ ParamsReader = (*Handler)(nil)

type Handler struct {
	viper                 *viper.Viper
	flags                 *pflag.FlagSet
	localZCliYamlFileName string
}

// New constructs a flagParams handler. notice receives one line per config
// file that was successfully read. Pass os.Stderr for production behavior or
// io.Discard / a buffer in tests.
func New(notice io.Writer) *Handler {
	if notice == nil {
		notice = os.Stderr
	}
	v := viper.New()
	v.SetEnvPrefix("ZEROPS")
	v.AutomaticEnv()

	cliDataPath, _, err := constants.ZcliYamlFilePath()
	if err == nil {
		v.SetConfigFile(cliDataPath)
	}
	if err := v.ReadInConfig(); err == nil {
		fmt.Fprintln(notice, "Using config file:", v.ConfigFileUsed())
	}

	h := &Handler{
		viper: v,
	}

	v.AddConfigPath(".")
	v.SetConfigName(constants.CliZcliYamlBaseFileName)
	v.SetConfigType("yaml")
	if err := v.MergeInConfig(); err == nil {
		fmt.Fprintln(notice, "Using config file:", v.ConfigFileUsed())
		h.localZCliYamlFileName = v.ConfigFileUsed()
	}

	return h
}

func (h *Handler) GetLocalZCliYamlFileName() (string, bool) {
	return h.localZCliYamlFileName, h.localZCliYamlFileName != ""
}

func (h *Handler) Bind(cmd *cobra.Command) {
	h.flags = cmd.Flags()
	_ = h.viper.BindPFlags(h.flags)
}

// OnCommandLine reports whether the flag is typed on the command line, also with an empty value.
func (h *Handler) OnCommandLine(name string) bool {
	return h.flags != nil && h.flags.Changed(name)
}

func capitalize(s string) string {
	if len(s) == 0 {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// kebabCaseToCamelCase this function here for backward compatibility for
// retrieving camel case values from envs or configs
func kebabCaseToCamelCase(kebab string) string {
	split := strings.Split(kebab, "-")
	camel := strings.ToLower(split[0])
	for _, s := range split[1:] {
		if s == "" {
			continue
		}
		camel += capitalize(s)
	}
	return camel
}

func (h *Handler) IsSet(name string) bool {
	return h.viper.IsSet(name) || h.viper.IsSet(kebabCaseToCamelCase(name))
}

// A flag has two viper keys: an env (ZEROPS_PROJECTID) and a config file in camelCase set the camelCase one, the command line and a config file in kebab-case the other.
// The getters read the camelCase key first, unless the flag is on the command line. An empty value there gives way to the other key.

func (h *Handler) GetString(name string) string {
	if value := h.viper.GetString(kebabCaseToCamelCase(name)); value != "" && !h.OnCommandLine(name) {
		return value
	}
	return h.viper.GetString(name)
}

func (h *Handler) GetStringSlice(name string) []string {
	if value := h.viper.GetStringSlice(kebabCaseToCamelCase(name)); len(value) > 0 && !h.OnCommandLine(name) {
		return value
	}
	return h.viper.GetStringSlice(name)
}

func (h *Handler) GetInt(name string) int {
	if value := h.viper.GetInt(kebabCaseToCamelCase(name)); value != 0 && !h.OnCommandLine(name) {
		return value
	}
	return h.viper.GetInt(name)
}

func (h *Handler) GetBool(name string) bool {
	if h.viper.GetBool(kebabCaseToCamelCase(name)) && !h.OnCommandLine(name) {
		return true
	}
	return h.viper.GetBool(name)
}
