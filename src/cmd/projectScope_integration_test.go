package cmd

import (
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestProjectScopeCommand checks that `zcli project scope` writes the project id to .zcli.yml, also if the file does not exist yet.
func TestProjectScopeCommand(t *testing.T) {
	tests := []struct {
		name     string
		existing string
	}{
		{name: "no .zcli.yml"},
		{name: "existing .zcli.yml", existing: "serviceId: " + pushServiceID + "\nprojectId: " + deleteOtherProjectID + "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			t.Chdir(t.TempDir())
			if tt.existing != "" {
				require.NoError(t, os.WriteFile(".zcli.yml", []byte(tt.existing), 0o600))
			}
			f.SeedLogin("test-token")
			f.HandleJSON("/api/rest/public/user/client-list", 200, map[string]any{
				"total": 1,
				"list": []map[string]any{{
					"id":       "00000000-0000-0000-0000-000000000001",
					"clientId": pushClientID,
					"userId":   "00000000-0000-0000-0000-000000000002",
					"status":   "ACTIVE",
					"roleCode": "ADMIN",
					"client":   map[string]any{"id": pushClientID, "accountName": "Acme Org"},
				}},
			})
			f.HandleJSON("/api/rest/public/client/"+pushClientID+"/project", 200, map[string]any{
				"total": 1,
				"list": []map[string]any{{
					"id":         pushProjectID,
					"clientId":   pushClientID,
					"name":       "demo-project",
					"mode":       "LIGHT",
					"status":     "ACTIVE",
					"created":    "2024-01-01T00:00:00.000Z",
					"lastUpdate": "2024-01-01T00:00:00.000Z",
					"tagList":    []string{},
				}},
			})

			res := f.Run("project", "scope", pushProjectID)

			require.Equalf(t, 0, res.ExitCode, "stderr=%q", res.Stderr)
			content, err := os.ReadFile(".zcli.yml")
			require.NoError(t, err)
			require.Contains(t, string(content), "projectId: "+pushProjectID+"\n")
			require.NotContains(t, string(content), deleteOtherProjectID)
		})
	}
}
