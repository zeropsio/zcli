package entity

import (
	"github.com/zeropsio/zerops-go/types"
	"github.com/zeropsio/zerops-go/types/enum"
	"github.com/zeropsio/zerops-go/types/stringId"
	"github.com/zeropsio/zerops-go/types/uuid"
)

type Project struct {
	Id          uuid.ProjectId         `json:"id"`
	Name        types.String           `json:"name"`
	Mode        enum.ProjectModeEnum   `json:"mode"`
	OrgId       uuid.ClientId          `json:"orgId"`
	OrgName     types.String           `json:"orgName"`
	Description types.Text             `json:"description"`
	Status      enum.ProjectStatusEnum `json:"status"`
}

var ProjectFields = entityTemplateFields[Project]()

type PostProject struct {
	OrgId        uuid.ClientId
	Name         types.String
	Tags         types.StringArray
	Mode         enum.ProjectModeEnum
	SshIsolation types.StringNull
	EnvIsolation types.StringNull
	Location     stringId.LocationIdNull
}
