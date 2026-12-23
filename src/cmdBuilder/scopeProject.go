package cmdBuilder

import (
	"context"

	"github.com/pkg/errors"
	"github.com/zeropsio/zcli/src/cliStorage"
	"github.com/zeropsio/zcli/src/entity"
	"github.com/zeropsio/zcli/src/entity/repository"
	"github.com/zeropsio/zcli/src/errorsx"
	"github.com/zeropsio/zcli/src/gn"
	"github.com/zeropsio/zcli/src/i18n"
	"github.com/zeropsio/zcli/src/optional"
	"github.com/zeropsio/zcli/src/terminal"
	"github.com/zeropsio/zcli/src/uxBlock"
	"github.com/zeropsio/zcli/src/uxBlock/models/input"
	"github.com/zeropsio/zcli/src/uxBlock/styles"
	"github.com/zeropsio/zcli/src/uxHelpers"
	"github.com/zeropsio/zerops-go/apiError"
	"github.com/zeropsio/zerops-go/errorCode"
	"github.com/zeropsio/zerops-go/types"
	"github.com/zeropsio/zerops-go/types/enum"
	"github.com/zeropsio/zerops-go/types/uuid"
)

type ProjectOption gn.Option[projectScope]

// WithCreateNewProject allows 'create new project' option in selector
func WithCreateNewProject() ProjectOption {
	return func(s *projectScope) {
		s.createNew = true
	}
}

// WithSkipSelectProject allows skip project select
func WithSkipSelectProject() ProjectOption {
	return func(s *projectScope) {
		s.skipSelect = true
	}
}

type projectScope struct {
	createNew  bool
	skipSelect bool
}

func ScopeProject(opts ...ProjectOption) ScopeLevel {
	return gn.ApplyOptions(opts...)
}

const ProjectArgName = "project-id"

func (p *projectScope) AddCommandFlags(cmd *Cmd) {
	cmd.StringFlag(ProjectArgName, "", i18n.T(i18n.ProjectIdFlag), ShortHand("P"))
}

func (p *projectScope) LoadSelectedScope(ctx context.Context, _ *Cmd, cmdData *LoggedUserCmdData) error {
	cmdData.ProjectSelector = p.SelectProject
	if p.skipSelect {
		return nil
	}

	projectId, typed, err := givenProjectId(cmdData)
	if err != nil {
		return err
	}

	var project entity.Project

	// service scope is set - use project from it, an empty project id on the command line decides nothing here
	if service, filled := cmdData.Service.Get(); filled {
		if typed && projectId != "" && projectId != service.ProjectId.Native() {
			return errors.New(i18n.T(i18n.ErrorServiceNotInProject, service.Name.Native(), service.ProjectId.Native(), projectId))
		}
		project, err = repository.GetProjectById(ctx, cmdData.RestApiClient, service.ProjectId)
		if err != nil {
			return err
		}
		cmdData.Project = optional.New(project)
		return nil
	}

	if typed && projectId == "" {
		return errors.New(i18n.T(i18n.ErrorEmptyProjectId))
	}

	project, found, err := findProject(ctx, cmdData, projectId)
	if err != nil {
		return err
	}
	if !found {
		project, found, err = p.SelectProject(ctx, cmdData)
		if err != nil {
			return err
		}
		if !found {
			return errors.New(i18n.T(i18n.SelectorAllowedOnlyInTerminal))
		}
	}
	cmdData.Project = optional.New(project)

	cmdData.UxBlocks.PrintInfo(styles.InfoWithValueLine(i18n.T(i18n.SelectedProject), project.Name.String()))

	return nil
}

// givenProjectId returns the project id from the --project-id flag, the argument, an env or a config file, in this order.
// An empty value on the command line gives way to a non-empty one there. typed is true if the flag or the argument is on the command line, also when it is empty.
// If the flag and the argument are two different project ids, givenProjectId returns an error.
func givenProjectId(cmdData *LoggedUserCmdData) (projectId string, typed bool, err error) {
	projectIds, hasArg := cmdData.Args[ProjectArgName]
	flagTyped := cmdData.Params.OnCommandLine(ProjectArgName)
	flagProjectId := cmdData.Params.GetString(ProjectArgName)
	if flagTyped && flagProjectId != "" && hasArg && projectIds[0] != "" && projectIds[0] != flagProjectId {
		return "", true, errors.New(i18n.T(i18n.ErrorTwoProjectIds, projectIds[0], flagProjectId))
	}
	switch {
	case flagTyped && flagProjectId != "":
		return flagProjectId, true, nil
	case hasArg && projectIds[0] != "":
		return projectIds[0], true, nil
	case flagTyped || hasArg:
		return "", true, nil
	default:
		return flagProjectId, false, nil
	}
}

// findProject returns the project with projectId, or the scoped project if projectId is empty.
// If the scoped project no longer exists, findProject clears the scope and returns no project, so that the caller can offer the selector.
func findProject(ctx context.Context, cmdData *LoggedUserCmdData, projectId string) (entity.Project, bool, error) {
	if projectId != "" {
		project, err := repository.GetProjectById(ctx, cmdData.RestApiClient, uuid.ProjectId(projectId))
		if err != nil {
			return entity.Project{}, false, errorsx.Convert(
				err,
				errorsx.InvalidUserInput(
					"id",
					errorsx.InvalidUserInputErrorMessage(
						func(_ apiError.Error, metaItemTyped map[string]interface{}) string {
							return i18n.T(i18n.ErrorInvalidProjectId, projectId, metaItemTyped["message"])
						},
					),
				),
			)
		}
		return project, true, nil
	}

	scopedProjectId, scoped := cmdData.CliStorage.Data().ScopeProjectId.Get()
	if !scoped {
		return entity.Project{}, false, nil
	}
	project, err := repository.GetProjectById(ctx, cmdData.RestApiClient, scopedProjectId)
	if err == nil {
		return project, true, nil
	}
	if !errorsx.Is(err, errorsx.ErrorCode(errorCode.ProjectNotFound)) {
		return entity.Project{}, false, err
	}
	if err = ProjectScopeReset(cmdData); err != nil {
		return entity.Project{}, false, err
	}
	if !terminal.IsTerminal() {
		return entity.Project{}, false, errors.New(i18n.T(i18n.ErrorScopedProjectNotFound, scopedProjectId.Native()))
	}
	cmdData.UxBlocks.PrintWarning(styles.WarningLine(i18n.T(i18n.ScopedProjectNotFound, scopedProjectId.Native())))
	return entity.Project{}, false, nil
}

func (p *projectScope) SelectProject(ctx context.Context, cmdData *LoggedUserCmdData, opts ...uxHelpers.ProjectSelectorOption) (entity.Project, bool, error) {
	selectedOptions := []uxHelpers.ProjectSelectorOption{
		uxHelpers.WithCreateNewProject(p.createNew),
	}
	selectedOptions = append(selectedOptions, opts...)
	selectedProject, err := uxHelpers.PrintProjectSelector(
		ctx,
		cmdData.RestApiClient,
		selectedOptions...,
	)
	if err != nil {
		return entity.Project{}, false, err
	}

	if selectedProject.Filled() {
		return selectedProject.Some(), true, nil
	} else if terminal.IsTerminal() {
		project, err := createNewProject(ctx, cmdData)
		if err != nil {
			return entity.Project{}, false, err
		}
		return project, true, nil
	}
	return entity.Project{}, false, nil
}

func createNewProject(ctx context.Context, cmdData *LoggedUserCmdData) (entity.Project, error) {
	var err error
	selectedOrg, err := uxHelpers.PrintOrgSelector(
		ctx,
		cmdData.RestApiClient,
		uxHelpers.WithOrgPickOnlyOneItem(true),
	)
	if err != nil {
		return entity.Project{}, err
	}

	cmdData.UxBlocks.PrintInfo(styles.InfoWithValueLine("Selected org", selectedOrg.Name.String()))

	label := styles.NewStringBuilder()
	label.WriteString("Type ")
	label.WriteStyledString(
		styles.SelectStyle().
			Bold(true),
		"project",
	)
	label.WriteString(" name")

	name, err := uxBlock.Run(
		input.NewRoot(
			ctx,
			input.WithLabel(label.String()),
			input.WithHelpPlaceholder(),
			input.WithPlaceholderStyle(styles.HelpStyle()),
			input.WithoutPrompt(),
		),
		input.GetValueFunc,
	)
	if err != nil {
		return entity.Project{}, err
	}

	location, err := uxHelpers.PrintLocationSelector(ctx, cmdData.RestApiClient)
	if err != nil {
		return entity.Project{}, err
	}
	cmdData.UxBlocks.PrintInfo(styles.InfoWithValueLine("Selected location", location.Name.String()))

	project, err := repository.PostProject(ctx, cmdData.RestApiClient, entity.PostProject{
		OrgId:    selectedOrg.Id,
		Name:     types.NewString(name),
		Mode:     enum.ProjectModeEnumLight,
		Location: location.Id.LocationIdNull(),
	})
	if err != nil {
		return entity.Project{}, err
	}
	cmdData.UxBlocks.PrintSuccessText("Project created")

	return project, nil
}

func ProjectScopeReset(cmdData *LoggedUserCmdData) error {
	_, err := cmdData.CliStorage.Update(func(data cliStorage.Data) cliStorage.Data {
		data.ScopeProjectId = uuid.ProjectIdNull{}
		return data
	})
	if err != nil {
		return err
	}

	return nil
}
