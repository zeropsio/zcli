package entity

import (
	"time"

	"github.com/zeropsio/zerops-go/types/uuid"
)

type VpnKey struct {
	Key       string
	ProjectId uuid.ProjectId
	// ProjectName lets vpn status name the project of the zerops VPN without asking the API. Older zcli versions drop it, and the next vpn up saves it again.
	ProjectName string `json:",omitzero"`
	CreatedAt   time.Time
}
