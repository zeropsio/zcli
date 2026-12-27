package cmd

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

const deleteOtherServiceID = "Y2xpLXRlc3Qtc2VydmljZQ"

// registerServiceDeleteStubs serves GET and DELETE for the given services of projectID, and GET for every project in projectIDs.
// It returns a func listing the service ids that received a DELETE.
func registerServiceDeleteStubs(f *fixture, projectIDs []string, projectID string, serviceIDs ...string) func() []string {
	var mu sync.Mutex
	var deleted []string

	for _, id := range projectIDs {
		f.HandleJSON("/api/rest/public/project/"+id, 200, map[string]any{
			"id":         id,
			"clientId":   pushClientID,
			"name":       "project-" + id,
			"mode":       "LIGHT",
			"status":     "ACTIVE",
			"created":    "2024-01-01T00:00:00.000Z",
			"lastUpdate": "2024-01-01T00:00:00.000Z",
			"tagList":    []string{},
		})
	}
	for _, id := range serviceIDs {
		f.Mux.HandleFunc("/api/rest/public/service-stack/"+id, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			if r.Method == http.MethodDelete {
				mu.Lock()
				deleted = append(deleted, id)
				mu.Unlock()
				_ = json.NewEncoder(w).Encode(deleteProcessBody("RUNNING"))
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                 id,
				"projectId":          projectID,
				"name":               "service-" + id,
				"status":             "ACTIVE",
				"serviceStackTypeId": "nodejs@20",
				"serviceStackTypeInfo": map[string]any{
					"serviceStackTypeName":        "Node.js",
					"serviceStackTypeCategory":    "USER",
					"serviceStackTypeVersionName": "20",
				},
				"project": map[string]any{
					"id":         projectID,
					"clientId":   pushClientID,
					"name":       "project-" + projectID,
					"mode":       "LIGHT",
					"status":     "ACTIVE",
					"created":    "2024-01-01T00:00:00.000Z",
					"lastUpdate": "2024-01-01T00:00:00.000Z",
					"tagList":    []string{},
				},
				"serviceStackTypeVersionId": "nodejs@20",
				"created":                   "2024-01-01T00:00:00.000Z",
				"lastUpdate":                "2024-01-01T00:00:00.000Z",
				"mode":                      "NON_HA",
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

// TestServiceDeleteCommand_TypedServiceBeatsDefaults checks that a service id from .zcli.yml or an env never replaces a typed one.
func TestServiceDeleteCommand_TypedServiceBeatsDefaults(t *testing.T) {
	for _, source := range []string{"config file", "env"} {
		for _, args := range [][]string{{deleteOtherServiceID}, {"--service-id", deleteOtherServiceID}} {
			t.Run(source+" "+args[0], func(t *testing.T) {
				f := newFixture(t)
				t.Chdir(t.TempDir())
				if source == "env" {
					t.Setenv("ZEROPS_SERVICEID", pushServiceID)
				} else {
					require.NoError(t, os.WriteFile(".zcli.yml", []byte("serviceId: "+pushServiceID+"\n"), 0o600))
				}
				f.SeedLogin("test-token")
				deleted := registerServiceDeleteStubs(f, []string{pushProjectID}, pushProjectID, pushServiceID, deleteOtherServiceID)

				res := f.Run(append([]string{"service", "delete", "--confirm"}, args...)...)

				require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
				require.Equal(t, []string{deleteOtherServiceID}, deleted())
			})
		}
	}
}

// TestServiceDeleteCommand_DefaultsWithoutTypedService checks that .zcli.yml and an env still name the service if nothing is typed.
func TestServiceDeleteCommand_DefaultsWithoutTypedService(t *testing.T) {
	for _, source := range []string{"config file", "env"} {
		t.Run(source, func(t *testing.T) {
			f := newFixture(t)
			t.Chdir(t.TempDir())
			if source == "env" {
				t.Setenv("ZEROPS_SERVICEID", deleteOtherServiceID)
			} else {
				require.NoError(t, os.WriteFile(".zcli.yml", []byte("serviceId: "+deleteOtherServiceID+"\n"), 0o600))
			}
			f.SeedLogin("test-token")
			deleted := registerServiceDeleteStubs(f, []string{pushProjectID}, pushProjectID, pushServiceID, deleteOtherServiceID)

			res := f.Run("service", "delete", "--confirm")

			require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
			require.Equal(t, []string{deleteOtherServiceID}, deleted())
		})
	}
}

// TestServiceDeleteCommand_TypedProjectBeatsDefaultService checks that a service from .zcli.yml never replaces a typed project of its own.
func TestServiceDeleteCommand_TypedProjectBeatsDefaultService(t *testing.T) {
	f := newFixture(t)
	t.Chdir(t.TempDir())
	require.NoError(t, os.WriteFile(".zcli.yml", []byte("serviceId: "+deleteOtherServiceID+"\n"), 0o600))
	f.SeedLogin("test-token")
	deleted := registerServiceDeleteStubs(f, []string{pushProjectID, deleteOtherProjectID}, deleteOtherProjectID, deleteOtherServiceID)

	for _, projectId := range []string{pushProjectID, ""} {
		res := f.Run("service", "delete", "--confirm", "--project-id", projectId)

		requireNonZeroExit(t, res)
		require.Empty(t, deleted())
	}
}

// TestServiceDeleteCommand_NoService checks that nothing is deleted if the typed service is empty or a lookup fails.
// Each case also serves the empty service id, which records a request that has lost its service id.
func TestServiceDeleteCommand_NoService(t *testing.T) {
	serverError := map[string]any{"error": map[string]any{"code": "internalServerError", "message": "internal server error"}}
	tests := []struct {
		name  string
		args  []string
		stubs func(f *fixture) func() []string
	}{
		{
			name: "empty argument",
			args: []string{""},
			stubs: func(f *fixture) func() []string {
				return registerServiceDeleteStubs(f, []string{pushProjectID}, pushProjectID, "", pushServiceID)
			},
		},
		{
			name: "empty argument and empty flag",
			args: []string{"", "--service-id", ""},
			stubs: func(f *fixture) func() []string {
				return registerServiceDeleteStubs(f, []string{pushProjectID}, pushProjectID, "", pushServiceID)
			},
		},
		{
			name: "empty project id next to a service name",
			args: []string{"service-" + pushServiceID, "--project-id", ""},
			stubs: func(f *fixture) func() []string {
				return registerServiceDeleteStubs(f, []string{pushProjectID}, pushProjectID, "", pushServiceID)
			},
		},
		{
			name: "the lookup of a service name fails",
			args: []string{"app"},
			stubs: func(f *fixture) func() []string {
				f.HandleJSON("/api/rest/public/service-stack/app", 500, serverError)
				return registerServiceDeleteStubs(f, []string{pushProjectID}, pushProjectID, "", pushServiceID)
			},
		},
		{
			name: "the lookup of the service's project fails",
			args: []string{deleteOtherServiceID},
			stubs: func(f *fixture) func() []string {
				f.HandleJSON("/api/rest/public/project/"+deleteOtherProjectID, 500, serverError)
				return registerServiceDeleteStubs(f, []string{pushProjectID}, deleteOtherProjectID, "", deleteOtherServiceID)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			t.Chdir(t.TempDir())
			f.SeedScopedLogin("test-token", pushProjectID)
			deleted := tt.stubs(f)

			res := f.Run(append([]string{"service", "delete", "--confirm"}, tt.args...)...)

			requireNonZeroExit(t, res)
			require.Empty(t, deleted())
		})
	}
}

// TestServiceDeleteCommand_EmptyBesideRealValue checks that an empty value on the command line gives way to a real one there, since it decides nothing.
func TestServiceDeleteCommand_EmptyBesideRealValue(t *testing.T) {
	for _, args := range [][]string{
		{deleteOtherServiceID, "--service-id", ""},
		{"", "--service-id", deleteOtherServiceID},
		{deleteOtherServiceID, "--project-id", ""},
		{"--service-id", deleteOtherServiceID, "--project-id", ""},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			f := newFixture(t)
			f.SeedScopedLogin("test-token", pushProjectID)
			deleted := registerServiceDeleteStubs(f, []string{pushProjectID}, pushProjectID, "", pushServiceID, deleteOtherServiceID)

			res := f.Run(append([]string{"service", "delete", "--confirm"}, args...)...)

			require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
			require.Equal(t, []string{deleteOtherServiceID}, deleted())
		})
	}
}

// TestServiceDeleteCommand_TwoOnCommandLine checks that the command line names one service and one project.
func TestServiceDeleteCommand_TwoOnCommandLine(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantDelete []string
	}{
		{name: "service of another project", args: []string{deleteOtherServiceID, "--project-id", pushProjectID}},
		{name: "service of the given project", args: []string{deleteOtherServiceID, "--project-id", deleteOtherProjectID}, wantDelete: []string{deleteOtherServiceID}},
		{name: "argument and flag name two services", args: []string{pushServiceID, "--service-id", deleteOtherServiceID}},
		{name: "argument is the name of the flag's service", args: []string{"service-" + deleteOtherServiceID, "--service-id", deleteOtherServiceID}, wantDelete: []string{deleteOtherServiceID}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.SeedLogin("test-token")
			deleted := registerServiceDeleteStubs(f, []string{pushProjectID, deleteOtherProjectID}, deleteOtherProjectID, pushServiceID, deleteOtherServiceID)

			res := f.Run(append([]string{"service", "delete", "--confirm"}, tt.args...)...)

			if tt.wantDelete == nil {
				requireNonZeroExit(t, res)
			} else {
				require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
			}
			require.Equal(t, tt.wantDelete, deleted())
		})
	}
}
