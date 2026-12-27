package cmdBuilder

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
	"github.com/zeropsio/zcli/src/constants"
	"github.com/zeropsio/zcli/src/flagParams"
)

// TestFlagPrecedence checks the order of the docs: a value on the command line, then an env, then .zcli.yml, then the flag's default.
// A config file names a flag in camelCase or kebab-case, an env by its name without dashes, and the command line accepts both cases.
func TestFlagPrecedence(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		env     map[string]string
		file    string
		flag    string
		want    any
		wantSet bool
	}{
		{name: "default", flag: "working-dir", want: "./"},
		{name: "camelCase config file", file: "workingDir: file", flag: "working-dir", want: "file", wantSet: true},
		{name: "kebab-case config file", file: "working-dir: file", flag: "working-dir", want: "file", wantSet: true},
		{name: "env beats config file", env: map[string]string{"ZEROPS_WORKINGDIR": "env"}, file: "workingDir: file", flag: "working-dir", want: "env", wantSet: true},
		{name: "env beats kebab-case config file", env: map[string]string{"ZEROPS_WORKINGDIR": "env"}, file: "working-dir: file", flag: "working-dir", want: "env", wantSet: true},
		{
			name:    "flag beats env and config file",
			args:    []string{"--working-dir", "typed"},
			env:     map[string]string{"ZEROPS_WORKINGDIR": "env"},
			file:    "workingDir: file",
			flag:    "working-dir",
			want:    "typed",
			wantSet: true,
		},
		{
			name:    "camelCase flag beats env and config file",
			args:    []string{"--workingDir", "typed"},
			env:     map[string]string{"ZEROPS_WORKINGDIR": "env"},
			file:    "workingDir: file",
			flag:    "working-dir",
			want:    "typed",
			wantSet: true,
		},
		{
			name:    "empty flag beats env and config file",
			args:    []string{"--working-dir", ""},
			env:     map[string]string{"ZEROPS_WORKINGDIR": "env"},
			file:    "workingDir: file",
			flag:    "working-dir",
			want:    "",
			wantSet: true,
		},
		{name: "bool default", flag: "no-wait", want: false},
		{name: "bool env", env: map[string]string{"ZEROPS_NOWAIT": "true"}, flag: "no-wait", want: true, wantSet: true},
		{name: "bool config file", file: "noWait: true", flag: "no-wait", want: true, wantSet: true},
		{name: "bool flag", args: []string{"--no-wait"}, flag: "no-wait", want: true, wantSet: true},
		{
			name:    "bool flag set to false beats env and config file",
			args:    []string{"--no-wait=false"},
			env:     map[string]string{"ZEROPS_NOWAIT": "true"},
			file:    "noWait: true",
			flag:    "no-wait",
			want:    false,
			wantSet: true,
		},
		{name: "int default", flag: "line-limit", want: 100},
		{name: "int config file", file: "lineLimit: 5", flag: "line-limit", want: 5, wantSet: true},
		{
			name:    "int flag set to 0 beats env and config file",
			args:    []string{"--line-limit", "0"},
			env:     map[string]string{"ZEROPS_LINELIMIT": "5"},
			file:    "lineLimit: 7",
			flag:    "line-limit",
			want:    0,
			wantSet: true,
		},
		{name: "slice default", flag: "path-to-file-or-dir", want: []string{"."}},
		{
			name:    "empty camelCase value gives way to a kebab-case one",
			file:    "workingDir: \"\"\nworking-dir: file",
			flag:    "working-dir",
			want:    "file",
			wantSet: true,
		},
		{name: "empty slice in a config file keeps the default", file: "pathToFileOrDir: []", flag: "path-to-file-or-dir", want: []string{"."}, wantSet: true},
		{name: "slice config file", file: "pathToFileOrDir: [a, b]", flag: "path-to-file-or-dir", want: []string{"a", "b"}, wantSet: true},
		{
			name:    "slice flag beats env and config file",
			args:    []string{"--path-to-file-or-dir", "x", "--path-to-file-or-dir", "y"},
			env:     map[string]string{"ZEROPS_PATHTOFILEORDIR": "env"},
			file:    "pathToFileOrDir: [a, b]",
			flag:    "path-to-file-or-dir",
			want:    []string{"x", "y"},
			wantSet: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(constants.CliZcliYamlFilePathEnvVar, filepath.Join(t.TempDir(), "zcli.yml"))
			t.Chdir(t.TempDir())
			for name, value := range tt.env {
				t.Setenv(name, value)
			}
			if tt.file != "" {
				require.NoError(t, os.WriteFile(".zcli.yml", []byte(tt.file+"\n"), 0o600))
			}
			params := flagParams.New(io.Discard)
			var got any
			var gotSet bool
			cmd := &cobra.Command{
				Use: "echo",
				Run: func(cmd *cobra.Command, _ []string) {
					params.Bind(cmd)
					switch tt.flag {
					case "no-wait":
						got = params.GetBool(tt.flag)
					case "line-limit":
						got = params.GetInt(tt.flag)
					case "path-to-file-or-dir":
						got = params.GetStringSlice(tt.flag)
					default:
						got = params.GetString(tt.flag)
					}
					gotSet = params.IsSet(tt.flag)
				},
			}
			cmd.Flags().String("working-dir", "./", "")
			cmd.Flags().Bool("no-wait", false, "")
			cmd.Flags().Int("line-limit", 100, "")
			cmd.Flags().StringSlice("path-to-file-or-dir", []string{"."}, "")
			cmd.SetGlobalNormalizationFunc(normalizeFlagNames)
			cmd.SetArgs(tt.args)

			require.NoError(t, cmd.Execute())
			require.Equal(t, tt.want, got)
			require.Equal(t, tt.wantSet, gotSet)
		})
	}
}
