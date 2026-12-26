package i18n

import "fmt"

var en = map[string]string{
	// root
	GuestWelcome: `Welcome to zCLI by Zerops!

To unlock the full potential of zCLI, you need to log in using your Zerops account.
Logging in enables you to access various features and interact with Zerops services seamlessly.

To log in using a browser, run:
zcli login

To log in with an authentication token generated in your Zerops account, run:
zcli login <your_token>

Alternatively, you can use the ZEROPS_TOKEN environment variable to authenticate:
export ZEROPS_TOKEN="<your_token>"

Note: The environment variable takes precedence over stored authentication data created by the login command, if both are present.

Replace <your_token> with the authentication token generated from your Zerops account.

Once logged in, you'll be able to manage projects, deploy applications, configure VPN,
and much more directly from the command line interface.

If you encounter any issues during the login process or have any questions,
feel free to find out how to contact our support team by running 'zcli support'.`,
	LoggedWelcome: `Welcome in Zerops!
You are logged as %s
and your %s.`,

	// env
	GlobalEnvVariables:        "Global Env Variables:",
	CurrentlyUsedEnvVariables: "Currently used variables:",

	// login
	CmdHelpLogin:          "Help for the login command.",
	CmdDescLogin:          "Log in to Zerops using a browser, or with a Zerops token",
	LoginSuccess:          "You are logged as %s <%s>",
	LoginBrowserFlag:      "Log in using a browser even when the ZEROPS_TOKEN env variable is set.",
	LoginEmptyToken:       "The token is empty. Run `zcli login` without arguments to log in using a browser.",
	LoginTokenAndBrowser:  "Use either a token or the --browser flag, not both.",
	LoginEnvToken:         "Using the token from the %s env variable.",
	LoginEnvOverrides:     "The %s env variable takes precedence over the browser login until you unset it.",
	LoginBrowserPrompt:    "You are not logged in. Log in using a browser?",
	LoginBrowserInCi:      "Browser login is not available in CI. Use `zcli login <token>` or the %s env variable.",
	LoginSessionExpired:   "Your login session expired. Run `zcli login` to log in again.",
	RegionNotFound:        "Selected region %s not found",
	RegionTableColumnName: "Name",

	// device login
	DeviceLoginConfirmCode:     "Confirm that your browser shows this code:",
	DeviceLoginBrowserOpened:   "Opened in your browser. If it did not open, visit the link above.",
	DeviceLoginOpenLink:        "Open the link above in your browser.",
	DeviceLoginWaiting:         "Waiting for approval (%s)",
	DeviceLoginExpired:         "The code expired. Press Enter for a new one, Ctrl+C to quit.",
	DeviceLoginExpiredError:    "The code expired. Run the command again to get a new one.",
	DeviceLoginPreviousExpired: "The previous code expired.",
	DeviceLoginDenied:          "The login was denied in the browser.",
	DeviceLoginSudoDenied:      "Sudo mode was denied in the browser.",

	// sudo
	CmdHelpSudo:        "Help for the sudo command.",
	CmdDescSudo:        "Show whether you are in sudo mode, and enable it using a browser",
	SudoOn:             "Sudo mode is on.",
	SudoOnFor:          "Sudo mode is on for %s more. Each command that needs it extends it.",
	SudoOff:            "Sudo mode is off.",
	SudoEnablePrompt:   "Enable sudo mode using a browser?",
	SudoRequiredPrompt: "This command needs sudo mode. Enable it using a browser?",
	SudoRequired:       "This command needs sudo mode. Run `zcli sudo` to enable it.",
	SudoInCi:           "Sudo mode cannot be enabled in CI. Use a token with sudo mode enabled.",
	SudoNotApplied:     "Sudo mode was approved, but the session is still not in sudo mode. Run `zcli sudo` again.",
	SudoTokenWithout:   "This token does not have sudo mode. Enable it in the token settings in the Zerops GUI.",

	// logout
	CmdHelpLogout:          "Help for the logout command.",
	CmdDescLogout:          "Disconnect from VPN and log out from your Zerops account",
	LogoutVpnDisconnecting: "Disconnecting from VPN. Please provide your password if prompted.",
	LogoutSuccess:          "Successfully logged out. You are now disconnected from Zerops services.",
	LogoutSuccessVpnLeft:   "Successfully logged out.",
	LogoutEnvToken:         "You are still authenticated by the %s env variable until you unset it.",
	LogoutRevokeFailed:     "The login session could not be revoked on the server: %s",
	LogoutNotLoggedIn:      "You are not logged in.",

	// scope
	CmdHelpScope: "Help for the scope command.",
	CmdDescScope: "Scope commands group",

	// scope project
	CmdHelpScopeProject: "Help for the scope project command.",
	CmdDescScopeProject: "Sets the scope for project. All commands that require project ID will use the selected one.",

	// scope reset
	CmdHelpScopeReset: "Help for the scope reset command.",
	CmdDescScopeReset: "Resets the scope for project and service.",

	// project
	CmdHelpProject: "Help for the project command.",
	CmdDescProject: "Project commands group",

	// project lit
	CmdHelpProjectList: "Help for the project list command.",
	CmdDescProjectList: "Lists all projects.",

	// project delete
	CmdHelpProjectDelete: "Help for the project delete command.",
	CmdDescProjectDelete: "Deletes a project and all of its services.",
	ProjectDeleteConfirm: "Project %s will be deleted? \n Are you sure?",
	ServiceDeleteConfirm: "Service %s will be deleted? \n Are you sure?",
	ProjectDeleting:      "Project is being deleted",
	ProjectDeleteFailed:  "Project deletion failed",
	ProjectDeleted:       "Project was deleted",

	// project delete
	CmdHelpProjectScope: "Help for the project scope command.",
	CmdDescProjectScope: "Set a project as default scope",

	// project import
	CmdHelpProjectImport:     "The project import command. Use \"-\" as importYamlPath for taking yaml content from stdin.",
	CmdDescProjectImport:     "Creates a new project with one or more services.",
	CmdDescProjectImportLong: "Creates a new project with one or more services according to the definition in the import YAML file.",
	ProjectImported:          "project imported",

	// project service import
	CmdHelpProjectServiceImport: "The project service import command. Use \"-\" as importYamlPath for taking yaml content from stdin.",
	CmdDescProjectServiceImport: "Creates one or more Zerops services in an existing project.",
	ServiceImported:             "service(s) imported",

	// service
	CmdHelpService: "Help for the service command.",
	CmdDescService: "Zerops service commands group",

	// service start
	CmdHelpServiceStart: "Help for the service start command.",
	CmdDescServiceStart: "Starts the Zerops service.",
	ServiceStarting:     "Service is being started",
	ServiceStartFailed:  "Service start failed",
	ServiceStarted:      "Service was started",

	// service stop
	CmdHelpServiceStop: "Help for the enable Zerops subdomain command.",
	CmdDescServiceStop: "Starts the Zerops service.",
	ServiceStopping:    "Service is being stopped",
	ServiceStopFailed:  "Service stop failed",
	ServiceStopped:     "Service was stopped",

	// service delete
	CmdHelpServiceDelete: "Help for the service delete command.",
	CmdDescServiceDelete: "Deletes the Zerops service.",
	ServiceDeleting:      "Service is being deleted",
	ServiceDeleteFailed:  "Service deletion failed",
	ServiceDeleted:       "Service was deleted",

	// service log
	CmdHelpServiceLog: "Help for the service log command.",
	CmdDescServiceLog: "Get service runtime or build log to stdout.",
	CmdDescServiceLogLong: "Returns service runtime or build log to stdout. By default, the command returns the last 100\n" +
		"log messages from all service runtime containers and exits.\n\n" +
		"Use the <serviceName> alone in the command to return log messages from all runtime containers.\n" +
		"Set <serviceName>@1 to return log messages from the first runtime container only.\n" +
		"Set <serviceName>@build to return log messages from the last build if available.",
	LogLimitInvalid:              "Invalid --limit value. Allowed interval is <1;1000>",
	LogMinSeverityInvalid:        "Invalid --minimum-severity value.",
	LogMinSeverityStringLimitErr: "Allowed values are EMERGENCY, ALERT, CRITICAL, ERROR, WARNING, NOTICE, INFORMATIONAL, DEBUG.",
	LogMinSeverityNumLimitErr:    "Allowed interval is <0;7>.",
	LogFormatInvalid:             "Invalid --format value. Allowed values are FULL, SHORT, JSON, JSONSTREAM.",
	LogFormatTemplateMismatch:    "--formatTemplate can be used only in combination with --format=FULL.",
	LogFormatStreamMismatch:      "--format=JSON cannot be used in combination with --follow. Use --format=JSONSTREAM instead.",
	LogFormatTemplateInvalid:     "Invalid --format-template content. The custom template failed with following error:",
	LogFormatTemplateNoSpace:     "Template items must be split by a (single) space.",
	LogNoBuildFound:              "No build was found for this service.",
	LogBuildStatusUploading:      "Service status UPLOADING, need to wait for app version data.",
	LogAccessFailed:              "Request for access to logs failed.",
	LogMsgTypeInvalid:            "Invalid --message-type value. Allowed values are APPLICATION, WEBSERVER.",
	LogReadingFailed:             "Log reading failed.",

	// service deploy
	CmdHelpServiceDeploy: "Help for the service deploy command.",
	CmdDescDeploy:        "Deploys your application to Zerops.",
	CmdDescDeployLong: "Deploys your application to Zerops. \n\n" +
		"pathToFileOrDir defines a path to one or more directories and/or files relative to the working\n" +
		"directory. The working directory is by default the current directory and can be changed\n" +
		"using the --working-dir flag. zCLI deploys selected directories and/or files to Zerops. \n\n" +
		"To build your application in Zerops, use the zcli push command instead.",
	DeployRunning:  "Deploy is running",
	DeployFailed:   "Deploy failed",
	DeployFinished: "Deploy finished",

	// push
	CmdHelpPush: "Help for the service push command.",
	CmdDescPush: "Builds your application in Zerops and deploys it",
	CmdDescPushLong: "Builds your application in Zerops and deploys it. \n\n" +
		"The command triggers the build pipeline defined in zerops.yml. Zerops.yml must be in the working\n" +
		"directory. The working directory is by default the current directory and can be changed\n" +
		"using the --working-dir flag. zCLI uploads all files and subdirectories of the working\n" +
		"directory to Zerops and starts the build pipeline. Files found in the .gitignore\n" +
		"file will be ignored.\n\n" +
		"If you just want to deploy your application to Zerops, use the zcli deploy command instead.",
	PushRunning:  "Application is deploying",
	PushFinished: "Application deployed",
	PushFailed:   "Application deploy failed",

	// push && deploy
	PushDeployCreatingPackageStart:  "Creating package",
	PushDeployCreatingPackageDone:   "Package created",
	PushDeployPackageSavedInto:      "Package file saved into: %s",
	PushDeployUploadingPackageStart: "Uploading package",
	PushDeployUploadingPackageDone:  "Package uploaded",
	PushDeployUploadPackageFailed:   "Package upload failed",
	PushDeployDeployingStart:        "Deploying service",
	PushDeployZeropsYamlEmpty:       "Config file zerops.yml is empty",
	PushDeployZeropsYamlFound:       "File zerops.yml found. Path: %s.",
	PushDeployZeropsYamlNotFound: "File zerops.yml not found. Checked paths: [%s]. \n" +
		" Please, create a zerops.yml file in the root directory of your project. \n" +
		" Alternatively you can use the --zerops-yaml flag to specify the path to the zerops.yml file or \n" +
		" use the --working-dir flag to set the working directory to the directory where the zerops.yml file is located.",

	// service list
	CmdHelpServiceList: "Help for the service list command.",
	CmdDescServiceList: "Lists all services in the project.",

	// service enable subdomain
	CmdHelpServiceEnableSubdomain: "the service stop command.",
	CmdDescServiceEnableSubdomain: "Enables access through Zerops subdomain.",
	ServiceEnablingSubdomain:      "enabling subdomain access",
	ServiceEnableSubdomainFailed:  "subdomain access enabling failed",
	ServiceEnabledSubdomain:       "subdomain access enabled",

	// status show debug logs
	CmdHelpStatusShowDebugLogs: "Help for the status show debug logs command.",
	CmdDescStatusShowDebugLogs: "Shows zCLI debug logs",
	DebugLogsNotFound:          "Debug logs not found",

	// version
	CmdHelpVersion: "Help for the version command.",
	CmdDescVersion: "Shows the current zCLI version",

	// support
	CmdHelpSupport: "Help for the support command.",
	CmdDescSupport: "How to contact Zerops support for assistance",
	Contact:        "You can contact Zerops support via:",
	Documentation: `Additionally, you can explore our documentation
at https://docs.zerops.io/references/cli for further details.`,

	// env
	CmdHelpEnv: "Help for the env command.",
	CmdDescEnv: "Displays global environment variables, their paths and additional options",

	// vpn
	CmdHelpVpn: "Help for the vpn command.",
	CmdDescVpn: "VPN commands group",

	// vpn up
	CmdHelpVpnUp: "Help for the vpn up command.",
	CmdDescVpnUp: "Connects to the Zerops VPN.",
	VpnUp:        "VPN connected",

	VpnConfigSaved:           "VPN config saved",
	VpnPrivateKeyCorrupted:   "VPN private key corrupted, a new one will be created",
	VpnPrivateKeyCreated:     "VPN private key created",
	VpnActivePrompt:          "VPN of %s is active.\nDisconnect it and connect %s?", // values: connected project, project to connect
	VpnActiveSamePrompt:      "VPN of %s is active. Connect it again?",
	VpnActiveNextPrompt:      "VPN of %s is active, and %s is connected next to it.\nDisconnect %s, so that names such as db.zerops lead to %s?",
	VpnActiveSameNoTerminal:  "VPN of %s is already active. To connect it again, add --auto-disconnect.",
	VpnActiveNextNoTerminal:  "%s is already connected next to %s. To make names such as db.zerops lead to %s, add --auto-disconnect.",
	VpnActiveNoTerminalMulti: "VPN of %s is active, and there is no terminal to ask about it. Add --multi to connect %s next to it, or --auto-disconnect to disconnect it first.",
	VpnActiveConnectBoth:     "CONNECT BOTH",
	VpnUnknownProject:        "an unknown project",
	VpnProjectById:           "project %s",
	VpnCheckingConnection:    "Checking VPN connection",
	VpnPingFailed: fmt.Sprintf("Wireguard adapter was created, but we are not able to establish a connection,"+
		"this could indicate a problem on our side. Please contact our support team via %s, %s or join our discord %s.", CustomerSupportLink, CustomerSupportEmail, DiscordCommunityLink),

	// vpn up next to another VPN
	VpnMultiFlag:                "If set, zcli connects the project next to any other VPN, without a question. Its services then have the names <service>.<zone>.zerops-project. A config file or an environment variable cannot set it.",
	VpnMultiAndAutoDisconnect:   "Use either --multi or --auto-disconnect, not both.",
	VpnOfProject:                "VPN of %s",
	VpnNamed:                    "VPN %s",
	VpnTunnelWaiting:            "Another zcli command is changing the VPNs of this computer. It may be waiting for a password or an approval. This command continues when it ends.",
	VpnTunnelAlreadyConnected:   "%s is already connected",
	VpnTunnelForeignConnected:   "%s was connected by another user of this computer or by sudo.",
	VpnTunnelForeignConfig:      "VPN %s is connected, but this user cannot read its config. Another user or sudo may have connected it. Take it down by its name: zcli vpn down %s",
	VpnTunnelReplacing:          "%s does not work, so zcli starts it again.",
	VpnTunnelNewSettings:        "%s gets new settings.",
	VpnTunnelDownFailed:         "%s could not be disconnected: %s",
	VpnTunnelSameNetwork:        "Network %s already leads to %s. Disconnect it first: zcli vpn down %s",
	VpnTunnelReconnect:          "Existing connections to %s no longer work. Open them again.",
	VpnTunnelOtherNetwork:       "This computer (%s) is already in network %s, which project %s also uses. Connect to its services over IPv6, for example with ssh -6.",
	VpnTunnelAddressCollision:   "%s is an address of this computer and also of %s in project %s. Connect to that service over IPv6, for example with ssh -6.",
	VpnTunnelDoesNotAnswer:      "%s is up, but it does not answer. This network may block WireGuard (UDP to %s). Try another network, for example a phone hotspot.",
	VpnTunnelResolverNotAsked:   "The VPN works, but this computer does not ask systemd-resolved for names. Link /etc/resolv.conf to /run/systemd/resolve/stub-resolv.conf.",
	VpnTunnelResolverNotRunning: "The VPN works, but names need systemd-resolved, which does not run. The project's DNS server is %s.",
	VpnTunnelNoNames:            "The VPN works, but %s does not resolve on this computer. The project's DNS server is %s.",
	VpnTunnelDnssec:             "The VPN works, but systemd-resolved checks the names of %s with DNSSEC, which the project's DNS server does not offer. Turn it off: sudo resolvectl dnssec %s no",
	VpnTunnelPolicyRules:        "The VPN works, but a group policy of this computer sets name rules (NRPT), so Windows ignores the rule that leads names in %s to the project's DNS server %s. Ask the administrator of this computer to add it to the policy.",
	VpnWindowsApprovalRefused:   "Windows did not get the administrator's approval, so the VPN was not changed. Run the command again and approve Windows PowerShell, which zcli runs as administrator to change the VPN.",
	VpnWindowsNoDesktop:         "Windows asks for the administrator's approval on the desktop, and this session has none. Run zcli in a terminal on the desktop, or in a terminal that runs as administrator.",
	VpnWindowsNotStarted:        "Windows did not run WireGuard as administrator: %s",
	VpnWindowsStepNotRun:        "zcli stopped before this change ran as administrator.",
	VpnTunnelDnsOverTls:         "The VPN works, but systemd-resolved asks the DNS server of %s over TLS, which the server does not offer. Turn it off: sudo resolvectl dnsovertls %s no",
	VpnNewKeyLeft:               "The new VPN key of %s could not be removed at Zerops: %s. Remove it: zcli vpn key remove %s -P %s",
	VpnTunnelNotChecked:         "%s is up. The connection was not checked.",
	VpnTunnelServices:           "Services of %s",
	VpnTunnelDnsServer:          "DNS server of %s",
	VpnTunnelShortNames:         "Short names, such as db.zerops, still lead to %s. For %s, use the long names.",
	VpnTunnelNoShortNames:       "Short names, such as db.zerops, do not work for %s. Use the long names.",
	VpnTunnelTakesTraffic:       "%s is also connected, and the project's traffic goes through it. Run zcli vpn down %s, then this command again.",
	VpnNoneConnected:            "No VPN is connected.",

	// vpn down
	CmdHelpVpnDown:        "Help for the vpn down command.",
	CmdDescVpnDown:        "Disconnects from the Zerops VPN.",
	VpnDown:               "VPN disconnected",
	VpnTunnelArg:          "project-id | vpn-name",
	VpnDownAllFlag:        "If set, disconnects the VPNs of all projects.",
	VpnDownTargetAndAll:   "Use either the name of a VPN or --all, not both.",
	VpnDownEmptyTarget:    "Name a VPN or a project ID, or use --all.",
	VpnDownOnlyTunnels:    "Still connected: %s. Disconnect one by its VPN name, for example zcli vpn down %s, or all with zcli vpn down --all.",
	VpnDownOthersStay:     "Still connected: %s. To disconnect all, run zcli vpn down --all.",
	VpnTunnelDown:         "%s disconnected",
	VpnTunnelNotConnected: "%s is not connected",
	VpnTunnelNotFound:     "No VPN with the name or project ID %s is connected. Run zcli vpn status to see the connected ones.",

	// vpn status
	CmdHelpVpnStatus:       "Help for the vpn status command.",
	CmdDescVpnStatus:       "Lists the connected Zerops VPNs and checks each of them. With a project ID or a VPN name, the exit code is 0 only if every VPN of that project answers and its names work on this computer.",
	VpnStatusWorks:         "works",
	VpnStatusDoesNotAnswer: "does not answer",
	VpnStatusNoNames:       "names do not work",
	VpnStatusNotChecked:    "cannot be checked",
	VpnStatusShortNames:    "Short names, such as db.zerops, reach services of %s.",
	VpnStatusLongNames:     "Services of %s also have long names, which always lead to %s: %s",
	VpnTunnelsConnected:    "Projects with a VPN of their own: %s.",

	// vpn clear
	CmdDescVpnClear:     "Disconnects the VPN of a project and removes its keys from Zerops and from this computer.",
	VpnClearMultiFlag:   "If set, removes only the VPN that zcli vpn up --multi made, with its key.",
	VpnClearNoTunnel:    "%s has no VPN made by --multi.",
	VpnTunnelKeyRemoved: "Removed registered public key from project via API: %s",
	VpnTunnelKeyLeft:    "The VPN key of %s is still registered at Zerops. After the next login, remove it: zcli vpn key remove %s -P %s",

	// vpn shared
	VpnWgQuickIsNotInstalled:        "wg-quick is not installed, please visit https://www.wireguard.com/install/",
	VpnResolveCtlIsNotInstalled:     "resolvectl is not installed, please install systemd-resolved or equivalent for your distribution",
	VpnWgQuickIsNotInstalledWindows: "wireguard is not installed, please visit https://www.wireguard.com/install/",
	VpnWgQuickAppArmor: "Ubuntu's AppArmor profile blocks wg-quick. Run these two commands once, then try again:\n" +
		"  sudo apt install apparmor-utils\n" +
		"  sudo aa-complain wg-quick",
	VpnIpv6Disabled: "IPv6 is off on this computer (%s is 1). Turn it on to connect a project next to another one.",

	// flags description
	RegionFlag:            "Choose one of Zerops regions. Use the \"zcli region list\" command to list all Zerops regions.",
	RegionUrlFlag:         "Zerops region file url.",
	BuildVersionName:      "Adds a custom version name. Automatically filled if the ZEROPS_VERSIONNAME environment variable exists.",
	BuildWorkingDir:       "Sets a custom working directory. Default working directory is the current directory.",
	BuildArchiveFilePath:  "If set, zCLI creates a tar.gz archive with the application code in the required path relative\nto the working directory. By default, no archive is created.",
	ZeropsYamlLocation:    "Sets a custom path to the zerops.yml file relative to the working directory. By default zCLI\nlooks for zerops.yml in the working directory.",
	NoGit:                 "If set, entire content of the working dir is uploaded as is.\nCan not be combined with --workspace-state or --deploy-git-folder flags.",
	UploadGitFolder:       "If set, zCLI the .git folder is also uploaded. By default, the .git folder is ignored.",
	PushWorkspaceState:    "Defines version of the workspace to be pushed:\nclean - pushes the HEAD without any local changes\nstaged - pushes only staged files\nall - pushes all staged and unstaged files",
	OrgIdFlag:             "If you have access to more than one organization, you must specify the org ID for which the\nproject is to be created.",
	LogLimitFlag:          "How many of the most recent log messages will be returned. Allowed interval is <1;1000>.\nDefault value = 100.",
	LogMinSeverityFlag:    "Returns log messages with requested or higher severity. Set either severity number in the interval\n<0;7> or one of following severity codes:\nEMERGENCY, ALERT, CRITICAL, ERROR, WARNING, NOTICE, INFORMATIONAL, DEBUG.",
	LogMsgTypeFlag:        "Select either APPLICATION or WEBSERVER log messages to be returned. Default value = APPLICATION.",
	LogShowBuildFlag:      "If set, zCLI will return build log messages instead of runtime log messages.",
	LogFollowFlag:         "If set, zCLI will continuously poll for new log messages. By default, the command will exit\nonce there are no more logs to display. To exit from this mode, use Control-C.",
	LogFormatFlag:         "The format of returned log messages. Following formats are supported: \nFULL: This is the default format. Messages will be returned in the complete Syslog format. \nSHORT: Returns only timestamp and log message.\nJSON: Messages will be returned as one JSON object.\nJSONSTREAM: Messages will be returned as stream of JSON objects.",
	LogFormatTemplateFlag: "Set a custom log format. Can be used only with --format=FULL.\nExample: --format-template=\"{{.Timestamp}} {{.Severity}} {{.Facility}} {{.Message}}\".\nSupports standard GoLang template format and functions.",
	ConfirmFlag:           "If set, zCLI will not ask for confirmation of destructive operations.",
	ServiceIdFlag:         "If you have access to more than one service, you must specify the service ID for which the\ncommand is to be executed.",
	ProjectIdFlag:         "If you have access to more than one project, you must specify the project ID for which the\ncommand is to be executed.",
	VpnAutoDisconnectFlag: "If set, zCLI will automatically disconnect from the VPN if it is already connected.",
	VpnMtuFlag:            "If set, the VPN uses this MTU. Without it, a VPN made by --multi keeps its MTU, and a new one uses 1280. If the VPN connects but large answers never arrive, try a lower value.",
	VerboseFlag:           "If set, additional data will be logged to the zcli debug log file.",
	ZeropsYamlSetup:       "Choose setup to be used from zerops.yml.",
	DisableLogs:           "Disable log output.",

	// archiveClient
	ArchClientWorkingDirectory:  "working directory: %s",
	ArchClientMaxOneTilde:       "only one ~(tilde) is allowed",
	ArchClientPackingDirectory:  "packing directory: %s",
	ArchClientPackingFile:       "packing file: %s",
	ArchClientFileAlreadyExists: "file [%s] already exists",
	ArchClientFileIgnored:       "file ignored: %s",

	// import
	ImportYamlOk:        "Yaml file was checked",
	ImportYamlEmpty:     "Config file import yaml is empty",
	ImportYamlTooLarge:  "Max. size of import yaml is 100 KB",
	ImportYamlFound:     "Import yaml found",
	ImportYamlNotFound:  "Import yaml not found",
	ImportYamlCorrupted: "Import yaml corrupted",
	ServiceCount:        "Number of services to be added: %d",
	QueuedProcesses:     "Queued processes: %d",
	CoreServices:        "Core services activation started",

	// status info
	StatusInfoCliDataFilePath:        "Zerops CLI data file path",
	StatusInfoLogFilePath:            "Zerops CLI log file path",
	StatusInfoWgConfigFilePath:       "Zerops CLI wg config file path",
	StatusInfoLoggedUser:             "Logged user",
	StatusInfoVpnStatus:              "VPN status",
	VpnCheckingConnectionIsActive:    "VPN connection is active",
	VpnCheckingConnectionIsNotActive: "VPN connection is not active",

	// //////////
	// global //
	// //////////
	ProcessInvalidState: "last command has finished with error, identifier for communication with our support: %s",

	CliTerminalModeEnvVar: "If enabled provides a rich UI to communicate with a user. Possible values: auto, enabled, disabled. Default value is auto.",
	CliLogFilePathEnvVar:  "Path to a log file.",
	CliDataFilePathEnvVar: "Path to data file.",

	UnknownTerminalMode:       "Unknown terminal mode: %s. Falling back to auto-discovery. Possible values: auto, enabled, disabled.",
	UnableToDecodeJsonFile:    "Unable to decode json file: %s",
	UnableToWriteCliData:      "Unable to write zcli data, paths tested: %s",
	UnableToWriteLogFile:      "Unable to write zcli debug log file, paths tested: %s",
	UnableToWriteWgConfigFile: "Unable to write zcli wireguard config file, paths tested: %s",

	// args
	ArgsOnlyOneOptionalAllowed: "optional arg %s can be only the last one",
	ArgsOnlyOneArrayAllowed:    "array arg %s can be only the last one",
	ArgsNotEnoughRequiredArgs:  "expected at least %d arg(s), got %d",
	ArgsTooManyArgs:            "expected no more than %d arg(s), got %d",

	// ux helpers
	ProjectSelectorListEmpty:       "It looks like you don't have any projects yet that match the criteria. Create a new project using `zcli project import` command.",
	ProjectSelectorPrompt:          "Please, select a project",
	ProjectSelectorOutOfRangeError: "We couldn't find a project with the index you entered. Please, try again or contact our support team.",
	ServiceSelectorListEmpty:       "Project doesn't have any services yet. Create a new service using `zcli project service-import` command",
	ServiceSelectorPrompt:          "Please, select a service",
	ServiceSelectorOutOfRangeError: "We couldn't find a service with the index you entered. Please, try again or contact our support team.",
	OrgSelectorListEmpty:           "You don't belong to any organization yet. Please, contact our support team.",
	OrgSelectorPrompt:              "Please, select an org",
	OrgSelectorOutOfRangeError:     "We couldn't find an org with the index you entered. Please, try again or contact our support team.",
	SelectorAllowedOnlyInTerminal:  "Interactive selection can be used only in terminal mode. Use command flags to specify missing parameters.",
	PromptAllowedOnlyInTerminal:    "Interactive prompt can be used only in terminal mode. Use --confirm=true flag to confirm it",

	UnauthenticatedUser: `unauthenticated user, login before proceeding with this command
zcli login
zcli login {token}
more info: https://docs.zerops.io/references/cli/`,

	// scope
	SelectedProject:         "Selected project",
	SelectedService:         "Selected service",
	ScopedProject:           "Scoped project",
	ScopedProjectNotFound:   "Scoped project wasn't found, select a different project using `zcli scope project` command.",
	PreviouslyScopedProject: "Previously scoped project",
	ScopeReset:              "Scope was reset",

	DestructiveOperationConfirmationFailed: "Destructive operation has to be confirmed.",

	// errors
	ErrorInvalidProjectId:       "Invalid project ID [%s], %s", // values: projectId, message
	ErrorInvalidScopedProjectId: "Invalid ID of the scoped project [%s], select a different project using `zcli scope project` command.",
	ErrorInvalidServiceId:       "Invalid service ID [%s], %s", // values: serviceId, message
	ErrorServiceNotFound:        "Service [%s] not found",
}
