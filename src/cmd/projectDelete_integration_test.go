package cmd

import (
	"encoding/json"
	"net/http"
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

const deleteOtherProjectID = "0vzEq7ETUceKlQdesTBLhQ"

// registerProjectDeleteStubs serves GET and DELETE for the given project ids and returns a func listing the ids that received a DELETE.
func registerProjectDeleteStubs(f *fixture, projectIDs ...string) func() []string {
	var mu sync.Mutex
	var deleted []string

	for _, id := range projectIDs {
		f.Mux.HandleFunc("/api/rest/public/project/"+id, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodDelete {
				mu.Lock()
				deleted = append(deleted, id)
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(deleteProcessBody("RUNNING"))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":         id,
				"clientId":   pushClientID,
				"name":       "project-" + id,
				"mode":       "LIGHT",
				"status":     "ACTIVE",
				"created":    "2024-01-01T00:00:00.000Z",
				"lastUpdate": "2024-01-01T00:00:00.000Z",
				"tagList":    []string{},
			})
		})
	}
	f.HandleJSON("/api/rest/public/process/"+pushDeployProcID, 200, deleteProcessBody("FINISHED"))

	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), deleted...)
	}
}

func deleteProcessBody(status string) map[string]any {
	return map[string]any{
		"id":              pushDeployProcID,
		"clientId":        pushClientID,
		"projectId":       pushProjectID,
		"status":          status,
		"sequence":        1,
		"actionName":      "DeleteProject",
		"created":         "2024-01-01T00:00:00.000Z",
		"lastUpdate":      "2024-01-01T00:00:00.000Z",
		"createdBySystem": false,
		"createdByUser":   map[string]any{},
		"serviceStacks":   []any{},
	}
}

// TestProjectDeleteCommand_ExplicitProjectBeatsSavedScope checks that a project id given explicitly, positional or as --project-id,
// is the project that gets deleted even when a different project is saved as the scope, and that the saved scope still applies without one.
func TestProjectDeleteCommand_ExplicitProjectBeatsSavedScope(t *testing.T) {
	tests := []struct {
		name       string
		scoped     bool
		args       []string
		wantDelete string
	}{
		{
			name:       "positional id with a saved scope",
			scoped:     true,
			args:       []string{"project", "delete", deleteOtherProjectID, "--confirm"},
			wantDelete: deleteOtherProjectID,
		},
		{
			name:       "positional id without a saved scope",
			args:       []string{"project", "delete", deleteOtherProjectID, "--confirm"},
			wantDelete: deleteOtherProjectID,
		},
		{
			name:       "flag with a saved scope",
			scoped:     true,
			args:       []string{"project", "delete", "--project-id", deleteOtherProjectID, "--confirm"},
			wantDelete: deleteOtherProjectID,
		},
		{
			name:       "the same id as argument and flag",
			scoped:     true,
			args:       []string{"project", "delete", deleteOtherProjectID, "--project-id", deleteOtherProjectID, "--confirm"},
			wantDelete: deleteOtherProjectID,
		},
		{
			name:       "empty flag beside a positional id",
			scoped:     true,
			args:       []string{"project", "delete", deleteOtherProjectID, "--project-id", "", "--confirm"},
			wantDelete: deleteOtherProjectID,
		},
		{
			name:       "empty positional beside a flag",
			scoped:     true,
			args:       []string{"project", "delete", "", "--project-id", deleteOtherProjectID, "--confirm"},
			wantDelete: deleteOtherProjectID,
		},
		{
			name:       "saved scope without an explicit id",
			scoped:     true,
			args:       []string{"project", "delete", "--confirm"},
			wantDelete: pushProjectID,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			if tt.scoped {
				f.SeedScopedLogin("test-token", pushProjectID)
			} else {
				f.SeedLogin("test-token")
			}
			deleted := registerProjectDeleteStubs(f, pushProjectID, deleteOtherProjectID)

			res := f.Run(tt.args...)

			require.Equalf(t, 0, res.ExitCode, "stderr=%q stdout=%q", res.Stderr, res.Stdout)
			require.Equal(t, []string{tt.wantDelete}, deleted())
		})
	}
}

// TestProjectDeleteCommand_TypedProjectBeatsDefaults checks that a project id from .zcli.yml or an env never replaces a typed one.
func TestProjectDeleteCommand_TypedProjectBeatsDefaults(t *testing.T) {
	for _, source := range []string{"config file", "env"} {
		for _, args := range [][]string{{deleteOtherProjectID}, {"--project-id", deleteOtherProjectID}} {
			t.Run(source+" "+args[0], func(t *testing.T) {
				f := newFixture(t)
				t.Chdir(t.TempDir())
				if source == "env" {
					t.Setenv("ZEROPS_PROJECTID", pushProjectID)
				} else {
					require.NoError(t, os.WriteFile(".zcli.yml", []byte("projectId: "+pushProjectID+"\n"), 0o600))
				}
				f.SeedLogin("test-token")
				deleted := registerProjectDeleteStubs(f, pushProjectID, deleteOtherProjectID)

				res := f.Run(append([]string{"project", "delete", "--confirm"}, args...)...)

				require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
				require.Equal(t, []string{deleteOtherProjectID}, deleted())
			})
		}
	}
}

// TestProjectDeleteCommand_DefaultsWithoutTypedProject checks that .zcli.yml and an env still name the project if nothing is typed.
func TestProjectDeleteCommand_DefaultsWithoutTypedProject(t *testing.T) {
	for _, source := range []string{"config file", "env"} {
		t.Run(source, func(t *testing.T) {
			f := newFixture(t)
			t.Chdir(t.TempDir())
			if source == "env" {
				t.Setenv("ZEROPS_PROJECTID", deleteOtherProjectID)
			} else {
				require.NoError(t, os.WriteFile(".zcli.yml", []byte("projectId: "+deleteOtherProjectID+"\n"), 0o600))
			}
			f.SeedScopedLogin("test-token", pushProjectID)
			deleted := registerProjectDeleteStubs(f, pushProjectID, deleteOtherProjectID)

			res := f.Run("project", "delete", "--confirm")

			require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
			require.Equal(t, []string{deleteOtherProjectID}, deleted())
		})
	}
}

// TestProjectDeleteCommand_NoProject checks that nothing is deleted if the typed id is empty, the scoped project no longer exists,
// or the argument and the flag name two different projects.
func TestProjectDeleteCommand_NoProject(t *testing.T) {
	const goneProjectID = "G8-hibDHVGa-oSHFNIeXBg"
	tests := []struct {
		name  string
		scope string
		args  []string
	}{
		{name: "empty argument", scope: pushProjectID, args: []string{""}},
		{name: "empty flag", scope: pushProjectID, args: []string{"--project-id", ""}},
		{name: "empty argument and empty flag", scope: pushProjectID, args: []string{"", "--project-id", ""}},
		{name: "scoped project is gone", scope: goneProjectID},
		{name: "argument and flag name two projects", scope: pushProjectID, args: []string{pushProjectID, "--project-id", deleteOtherProjectID}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			if tt.scope != "" {
				f.SeedScopedLogin("test-token", tt.scope)
			} else {
				f.SeedLogin("test-token")
			}
			// The empty id records a request that has lost its project id.
			deleted := registerProjectDeleteStubs(f, "", pushProjectID, deleteOtherProjectID)
			f.HandleJSON("/api/rest/public/project/"+goneProjectID, 404, map[string]any{
				"error": map[string]any{"code": "projectNotFound", "message": "project not found"},
			})

			res := f.Run(append([]string{"project", "delete", "--confirm"}, tt.args...)...)

			requireNonZeroExit(t, res)
			require.Empty(t, deleted())
			if tt.scope == goneProjectID {
				require.False(t, f.LoadStorage().ScopeProjectId.Filled())
			}
		})
	}
}
