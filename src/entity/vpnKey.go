package entity

import (
	"time"

	"github.com/zeropsio/zerops-go/types/uuid"
)

type VpnKey struct {
	Key       string
	ProjectId uuid.ProjectId
	// ProjectName and Domain let commands name the project of the zerops VPN and its long service names without asking the API.
	// Older zcli versions drop them, and the next vpn up saves them again.
	ProjectName string `json:",omitzero"`
	Domain      string `json:",omitzero"`
	CreatedAt   time.Time
}
