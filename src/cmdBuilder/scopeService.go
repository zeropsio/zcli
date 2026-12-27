package cmdBuilder

import (
	"context"

	"github.com/pkg/errors"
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
	"github.com/zeropsio/zcli/src/yamlReader"
	"github.com/zeropsio/zerops-go/apiError"
	"github.com/zeropsio/zerops-go/errorCode"
	"github.com/zeropsio/zerops-go/types"
	"github.com/zeropsio/zerops-go/types/uuid"
)

type ServiceOption gn.Option[serviceScope]

// WithCreateNewService allows 'create new service' option in selector
func WithCreateNewService() ServiceOption {
	return func(s *serviceScope) {
		s.createNew = true
	}
}

func WithProjectScopeOptions(opts ...ProjectOption) ServiceOption {
	return func(s *serviceScope) {
		s.parent = ScopeProject(opts...)
	}
}

type serviceScope struct {
	parent ScopeLevel

	createNew bool
}

func ScopeService(opts ...ServiceOption) ScopeLevel {
	return gn.ApplyOptionsWithDefault(
		serviceScope{
			parent: ScopeProject(),
		},
		opts...,
	)
}

const ServiceArgName = "service-id-or-name"
const serviceFlagName = "service-id"

func (s *serviceScope) AddCommandFlags(cmd *Cmd) {
	cmd.StringFlag(serviceFlagName, "", i18n.T(i18n.ServiceIdFlag), ShortHand("S"))
	s.parent.AddCommandFlags(cmd)
}

func (s *serviceScope) LoadSelectedScope(ctx context.Context, cmd *Cmd, cmdData *LoggedUserCmdData) error {
	var service entity.Service
	var err error

	serviceId := cmdData.Params.GetString(serviceFlagName)
	serviceIdOrName, hasArg := cmdData.Args[ServiceArgName]
	flagTyped := cmdData.Params.OnCommandLine(serviceFlagName)
	// An empty value on the command line gives way to a non-empty one there, and is refused if it is the only one.
	if (flagTyped || hasArg) && (!flagTyped || serviceId == "") && (!hasArg || serviceIdOrName[0] == "") {
		return errors.New(i18n.T(i18n.ErrorEmptyServiceId))
	}
	// A service id from an env or a config file does not stand in for an empty project id on the command line.
	if !flagTyped && !hasArg && cmdData.Params.OnCommandLine(ProjectArgName) && cmdData.Params.GetString(ProjectArgName) == "" {
		return errors.New(i18n.T(i18n.ErrorEmptyProjectId))
	}

	// A non-empty --service-id flag beats the argument, and the argument beats a service id from an env or a config file.
	// If both the flag and the argument are non-empty, they must name the same service.
	if serviceId != "" && (flagTyped || !hasArg) {
		service, err = repository.GetServiceById(
			ctx,
			cmdData.RestApiClient,
			uuid.ServiceStackId(serviceId),
		)
		if err != nil {
			return errorsx.Convert(
				err,
				errorsx.InvalidUserInput(
					"id",
					errorsx.InvalidUserInputErrorMessage(
						func(_ apiError.Error, metaItemTyped map[string]interface{}) string {
							return i18n.T(i18n.ErrorInvalidServiceId, serviceId, metaItemTyped["message"])
						},
					),
				),
			)
		}
		if hasArg && serviceIdOrName[0] != "" && serviceIdOrName[0] != service.Id.Native() && serviceIdOrName[0] != service.Name.Native() {
			return errors.New(i18n.T(i18n.ErrorTwoServices, serviceIdOrName[0], serviceId))
		}
		cmdData.Service = optional.New(service)
	}

	// try to find by serviceId
	if hasArg && !cmdData.Service.Filled() && len(serviceIdOrName[0]) == 22 {
		service, err = repository.GetServiceById(ctx, cmdData.RestApiClient, uuid.ServiceStackId(serviceIdOrName[0]))
		if err != nil {
			return err
		}
		cmdData.Service = optional.New(service)
	}

	// we have to load project, because we need projectId
	if err := s.parent.LoadSelectedScope(ctx, cmd, cmdData); err != nil {
		return err
	}
	project := cmdData.Project.Some()

	if hasArg && !cmdData.Service.Filled() {
		service, err = repository.GetServiceByIdOrName(ctx, cmdData.RestApiClient, project.Id, serviceIdOrName[0])
		if err != nil {
			return err
		}
		cmdData.Service = optional.New(service)
	}

	// interactive selector of service
	if !cmdData.Service.Filled() {
		var selectedService optional.Null[entity.Service]
		selectedService, err = uxHelpers.PrintServiceSelector(
			ctx,
			cmdData.RestApiClient,
			project,
			uxHelpers.WithCreateNewService(s.createNew),
		)
		if err != nil {
			return err
		}

		if selectedService.Filled() {
			service = selectedService.Some()
		} else if terminal.IsTerminal() {
			service, err = createNewService(ctx, project, cmdData)
			if err != nil {
				return err
			}
		}

		cmdData.Service = optional.New(service)
	}

	cmdData.UxBlocks.PrintInfo(styles.InfoWithValueLine(i18n.T(i18n.SelectedService), service.Name.String()))

	return nil
}

func createNewService(ctx context.Context, project entity.Project, cmdData *LoggedUserCmdData) (entity.Service, error) {
	configContent, err := yamlReader.ReadZeropsYamlContent(
		cmdData.UxBlocks,
		cmdData.Params.GetString("working-dir"),
		cmdData.Params.GetString("zerops-yaml-path"),
	)
	if err != nil {
		return entity.Service{}, err
	}

	setups, err := yamlReader.ReadZeropsYamlSetups(configContent)
	if err != nil {
		return entity.Service{}, err
	}

	label := styles.NewStringBuilder()
	label.WriteString("Type ")
	label.WriteStyledString(
		styles.SelectStyle().
			Bold(true),
		"service",
	)
	label.WriteString(" name")

	name, err := uxBlock.Run(
		input.NewRoot(
			ctx,
			input.WithLabel(label.String()),
			input.WithHelpPlaceholder(),
			input.WithPlaceholderStyle(styles.HelpStyle()),
			input.WithoutPrompt(),
			input.WithSetSuggestions(setups),
		),
		input.GetValueFunc,
	)
	if err != nil {
		return entity.Service{}, err
	}

	// Service-level location picker is intentionally disabled for now —
	// users should not be prompted for location on service creation yet.
	// location, err := uxHelpers.PrintLocationSelector(ctx, cmdData.RestApiClient)
	// if err != nil {
	// 	return entity.Service{}, err
	// }
	// cmdData.UxBlocks.PrintInfo(styles.InfoWithValueLine("Selected location", location.Name.String()))

	process, service, err := repository.PostGenericService(
		ctx,
		cmdData.RestApiClient,
		entity.PostService{
			ProjectId: project.Id,
			Name:      types.NewString(name),
			Mode:      entity.ServiceModeNonHa,
			// Location:  location.Id.LocationIdNull(),
		},
	)
	if err != nil {
		if apiError.HasErrorCode(err, errorCode.ServiceStackNameUnavailable) {
			service, err := repository.GetServiceByName(ctx, cmdData.RestApiClient, project.Id, types.NewString(name))
			if err != nil {
				return entity.Service{}, err
			}
			return service, nil
		}
		return entity.Service{}, err
	}

	if err := uxHelpers.ProcessCheckWithSpinner(
		ctx,
		cmdData.UxBlocks,
		[]uxHelpers.Process{
			{
				F:                   uxHelpers.CheckZeropsProcess(process.Id, cmdData.RestApiClient, cmdData.UxBlocks),
				RunningMessage:      "Creating service",
				ErrorMessageMessage: "Service creation failed",
				SuccessMessage:      "Service created",
			},
		},
	); err != nil {
		return entity.Service{}, err
	}
	service, err = repository.GetServiceById(ctx, cmdData.RestApiClient, service.Id)
	if err != nil {
		return entity.Service{}, err
	}
	return service, nil
}
