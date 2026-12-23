package cmd

import (
	"encoding/json"
	"net/http"
	"os"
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

	res := f.Run("service", "delete", "--confirm", "--project-id", pushProjectID)

	requireNonZeroExit(t, res)
	require.Empty(t, deleted())
}
