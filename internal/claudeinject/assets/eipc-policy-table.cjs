'use strict';

// Table-driven EIPC policy for the isolated Claude Desktop (plan §14, D9–D16).
// Pure data: eipc-policy.cjs evaluates it, eipc-policy-shapes.cjs names the
// result builders. The table is version-neutral; testdata/eipc-members-*.json
// pins the members each attested Desktop release actually registers.
//
// Six rule kinds:
//   'pass'                                   call upstream unchanged
//   {audit: tag, record?}                    call upstream, write one audit line (no argument values)
//   {deny: {result|shape|throw, notice?}}    never call upstream; answer the upstream shape or throw
//   {denyIf: {arg, equals}|{check}, deny}    deny only when the argument/predicate matches
//   {rewrite: {result|shape}|{after}}        answer a fixed shape, or transform the upstream result
//   {filterArgs: name}                       call upstream with policy-filtered arguments
// Resolution: channels (full name) → class member → namespace member →
// class default → namespace default → 'pass'. A class whose default denies
// also refuses members upstream adds later (fail closed).

const W = 'claude.web';
const S = 'claude.settings';
const remoteControlUnavailable = '隔离环境不支持远程控制';
const chromeUnavailable = '隔离环境不支持 Claude in Chrome';
const extensionsUnavailable = '隔离环境不支持浏览器扩展';
const remoteFolderBlocked = '隔离环境只允许在本地沙箱运行 Cowork，已阻止把本机文件夹交给云端会话。';
const remoteHostUnavailable = '隔离环境不支持远程会话';
const deny = rule => ({deny: rule});
const audit = (tag, record) => (record ? {audit: tag, record} : {audit: tag});
function denyAll(names, rule) {
  return Object.fromEntries(names.map(name => [name, deny(rule)]));
}
function auditAll(names, tag) {
  return Object.fromEntries(names.map(name => [name, audit(tag)]));
}

const namespaces = {
  // H18: 1Password account binding and form/password filling.
  'claude.fizzyFrost': {drop: true, default: deny({result: null}), members: {
    start: deny({result: {result: 'unavailable'}}), startForCard: deny({result: {result: 'unavailable'}}),
    openApprovalLink: deny({result: {opened: false}}), openApproval: deny({result: {opened: false}}),
    denyApproval: deny({result: {denied: false}}), takeOtherRoad: deny({result: {denied: false}}),
  }, stores: {
    state: {rewrite: {result: {phase: 'not_connected'}}},
    loginRequests: {rewrite: {result: []}}, connectPrompts: {rewrite: {result: []}},
  }},
  'claude.quietLantern': {drop: true, default: deny({result: null}), members: {
    pressApprove: deny({result: false}), raise: deny({result: 0}),
  }},
  // D15: browser extensions in the built-in browser.
  'claude.paneExtensions': {drop: true, default: deny({result: false}), members: {
    removeInstalledExtension: 'pass', removePaneExtension: 'pass', dismissDisabledNotice: 'pass',
    setExtensionRefusalReady: 'pass', setExtensionRefusalsDrawn: 'pass', setExtensionRemovalDrawn: 'pass',
    getPaneExtensions: {rewrite: {result: {available: false}}},
    getInstalledExtensions: {rewrite: {result: {available: false}}},
    checkForExtensionUpdates: {rewrite: {result: {completed: true}}},
    setInstalledExtensionEnabled: deny({result: 'refused'}),
    answerExtensionAdd: deny({result: 'refused'}),
    setExtensionAddReady: deny({result: undefined}), setShowsExtensionTabs: deny({result: undefined}),
  }},
};

const classes = {
  // D9: Remote Control, including device registration.
  [`${W}.RemoteControlServing`]: {default: deny({result: {outcome: 'unavailable'}}),
    members: {disable: 'pass', removeFolder: 'pass', disconnectCloudSession: 'pass'},
    stores: {remoteControlServeStatus: {rewrite: {shape: 'remoteControlServeOff'}}}},
  [`${W}.DeviceRegistry`]: {default: deny({throw: 'unsupported_build'}),
    members: {getAvailability: {rewrite: {result: {available: false, isHardwareBacked: false, reason: 'unsupported_build'}}}}},
  [`${W}.LocalSessions`]: {members: {
    toggleRemoteControl: {denyIf: {arg: 1, equals: true}, deny: {result: {ok: false, reason: 'unavailable', error: remoteControlUnavailable}}},
    setSessionPhoneApproval: {denyIf: {arg: 1, equals: true}, deny: {result: {}}},
    getSessionPhoneApproval: {rewrite: {result: {}}},
    getRemoteControlStartState: {rewrite: {result: {defaultOn: false, overridable: false, unavailable: 'unavailable'}}},
    enableCliRemoteControl: deny({result: {ok: false}}),
    respondToSendToProjectRemoteControlOffer: deny({result: false}),
    remoteStartMcpConfigStarted: deny({result: undefined}),
    respondRemoteStartMcpConfig: deny({result: undefined}),
    // D10: local MCP servers are never handed to cloud/remote sessions.
    replaceRemoteMcpServers: deny({result: null}),
    resendRemoteMcpServers: deny({result: {known: false}}),
    applyFlagSettings: {filterArgs: 'claudeFlagSettings'},
    // D16 family: local MCP is a core feature; record the call, never its arguments.
    mcpCallTool: audit('local_mcp_call'),
    // H40: SSH, Coder and WSL remote sessions. No saved hosts or distros are
    // listed, and connecting or starting one answers the upstream failure shape.
    getSSHConfigs: {rewrite: {result: []}},
    getTrustedSSHHosts: {rewrite: {result: []}},
    getSSHHostCommands: {rewrite: {result: {entries: []}}},
    listWslDistros: {rewrite: {result: []}},
    setSSHConfigs: deny({result: undefined}),
    setTrustedSSHHosts: deny({result: undefined}),
    testSSHConnection: deny({result: {valid: false, error: remoteHostUnavailable}}),
    probeSSHConnection: deny({result: {valid: false, error: remoteHostUnavailable}}),
    forceReconnectSSH: deny({result: undefined}),
    createSSHCommandHost: deny({result: false}),
    canStartWslSession: deny({result: false}),
    wantCoderWorkspaces: deny({result: false}),
    runSSHRemedy: deny({result: {outcome: 'unavailable'}}),
    sshHostMcpCallTool: deny({throw: remoteHostUnavailable}),
    sshHostMcpReadResource: deny({throw: remoteHostUnavailable}),
  }},
  [`${W}.LocalAgentModeSessions`]: {members: {
    // D10: folders on this computer are never lent to cloud sessions. The
    // bootstrap fence answers grantRemoteSessionFolders first (notice + audit).
    grantRemoteSessionFolders: deny({throw: remoteFolderBlocked}),
    grantRemoteSessionFolder: deny({throw: remoteFolderBlocked}),
    reattachRemoteSessionFolders: deny({result: {granted: [], addedDirectoryMountPaths: [], declineReason: 'not_asked', recordUnconfirmed: false}}),
    browseAndGrantRemoteSessionFolder: deny({result: {ok: false, error: '隔离环境不允许把本机文件夹交给云端会话'}}),
    grantRoutineFolders: deny({result: {granted: []}}),
    allowRoutineFolders: deny({result: {granted: []}}),
    replaceRemoteMcpServers: deny({result: null}),
    resendRemoteMcpServers: deny({result: {known: false}}),
    getSessionsBridgeEnabled: {rewrite: {result: false}},
    setSessionsBridgeEnabled: {denyIf: {arg: 0, equals: true}, deny: {result: undefined}},
    kickBridgePoll: deny({result: undefined}),
    getBridgeConsent: {rewrite: {result: false}},
    respondBridgePermissionPreflight: deny({result: undefined}),
    refetchMyAccess: deny({result: undefined}),
    // D11: the five Files API upload/staging methods.
    startEarlyRemoteAttachmentUpload: deny({result: null}),
    stageRemoteSessionAttachmentsViaFilesApi: deny({shape: 'filesApiStageDisabled', arg: 1}),
    stageRemoteSessionAttachmentsWithEarlyUploads: deny({shape: 'filesApiStageDisabled', arg: 1}),
    uploadRemoteAttachmentsToFilesApi: deny({shape: 'filesApiUploadDisabled', arg: 0}),
    uploadRemoteAttachmentsWithEarlyUploads: deny({shape: 'filesApiUploadDisabled', arg: 0}),
    getRemoteAttachmentMaxBytes: {rewrite: {result: 0}},
    // D5: Claude in Chrome.
    callChromeToolForRemoteSession: deny({throw: chromeUnavailable}),
    closeRemoteSessionTabGroup: deny({result: undefined}),
    syncRemoteSessionTabGroupTitle: deny({result: undefined}),
    setChromePermissionMode: deny({result: false}),
    // D12: draft-ahead joins the local route attestation; no throw.
    canStartDraftAhead: {denyIf: {check: 'coworkRouteUnready'}, deny: {result: false}},
    startDraftAhead: {denyIf: {check: 'coworkRouteUnready'}, deny: {result: null}},
    mcpCallTool: audit('local_mcp_call'),
    directMcpCallTool: audit('local_mcp_call', {arg: 0, as: 'server'}),
  }},
  [`${W}.CoworkSpaces`]: {members: {
    setRemoteSessionSpace: deny({result: false}),
    appendRemoteSessionSpaceFolders: deny({result: false}),
  }},
  [`${W}.Launch`]: {members: {
    // D10: the built-in browser is never served to a cloud session.
    serveRemoteBrowserSession: deny({result: false}),
    startRemoteBrowserPreview: deny({result: null}),
    mainAnswersRemoteBrowserAsk: deny({result: false}),
    keepsRemoteBrowserPane: deny({result: false}),
    recordRemotePaneOriginDecision: deny({result: false}),
    admitRemotePaneOriginOnce: deny({result: false}),
    resolveRemotePaneConsent: deny({result: {kind: 'deny'}}),
    setRemoteBrowserAllowed: {denyIf: {arg: 0, equals: true}, deny: {result: 'unavailable'}},
    // H15: "import sign-ins from your browser" reads the real browser's
    // keychain item and profile. Answer the upstream gate_off shapes.
    getChromeImportAvailability: {rewrite: {result: {available: false, reason: 'gate_off'}}},
    getCoworkChromeImportAvailability: {rewrite: {result: {available: false, reason: 'gate_off'}}},
    listChromeImportProfiles: {rewrite: {result: []}},
    listChromeImportSites: deny({result: {ok: false, error: 'gate_off'}}),
    importChromeLogins: deny({result: {ok: false, error: 'gate_off'}}),
    getChromeImportSharedOffer: {rewrite: {result: {offer: false, sites: 0}}},
    acceptChromeImportSharedOffer: deny({result: {ok: false, error: 'gate_off'}}),
    getSignInToKeep: {rewrite: {result: null}},
    keepSignIn: deny({result: false}),
  }},
  // H30: hand-off of a conversation or file to Office (Claude add-in).
  'claude.officeAddin.OfficeAddinFiles': {members: {
    isFeatureEnabled: {rewrite: {result: false}},
    queuePorterHandoff: deny({result: {queued: false}}),
    downloadAndQueuePorterHandoff: deny({result: {queued: false}}),
    openPorterSessionFile: deny({result: {queued: false}}),
    probePorterOpenTarget: {rewrite: {result: {status: 'none'}}},
  }},
  // H40, H30: the page hides remote-host and Office hand-off entries when
  // these features report unavailable.
  [`${S}.AppFeatures`]: {members: {
    getSupportedFeatures: {rewrite: {after: 'remoteHostFeaturesOff'}},
  }},
  // D5: Claude in Chrome (whole class, default deny).
  [`${W}.ChromeExtension`]: {default: deny({throw: chromeUnavailable}), members: {
    isInstalled: {rewrite: {result: false}},
    getConnectedExtensions: {rewrite: {result: []}},
    getBrowserActivity: {rewrite: {result: []}},
    restartChrome: deny({result: false}),
    launchBrowser: deny({result: false}),
    installExtension: deny({result: {status: 'error', error: chromeUnavailable}}),
    readTabAsk: deny({result: null}),
    showSessionTab: deny({result: undefined}),
    answerTabAsk: deny({result: undefined}),
  }},
  // D15: MCP desktop extensions. installFromDirectory installs silently;
  // the five siblings show a native confirmation and stay allowed.
  [`${S}.Extensions`]: {members: {
    installFromDirectory: deny({result: {installedId: null, refusal: {status: 403, errorCode: 'isolated_blocked', serverMessage: '隔离环境不允许从目录安装扩展'}}}),
    ...auditAll(['installDxtFromDirectory', 'installDxtUnpacked', 'installExtensionFromPreview', 'handleDxtFile', 'showInstallDxtDialog'], 'mcpb_install'),
  }},
  // D14: artifact apps open in Claude; installing to the desktop is unavailable.
  'claude.artifactApps.ArtifactApps': {members: {
    installFromPage: deny({result: 'unavailable', notice: 'artifactInstallUnavailable'}),
    requestInstall: deny({result: 'unavailable', notice: 'artifactInstallUnavailable'}),
  }},
  // D16: simulators stay available; destructive and download calls are recorded.
  'claude.simulator.Simulator': {members: {
    ...auditAll(['velvetFlameRemove', 'velvetFlameRuntimeRemove', 'deleteDevice', 'eraseDevice'], 'simulator_delete'),
    ...auditAll(['createDevice', 'startAndroidCliCreate', 'startSetupDownload'], 'simulator_create'),
  }},
  // Scheduled tasks stay available and are recorded.
  [`${W}.CCDScheduledTasks`]: {members: auditAll(['createScheduledTask', 'updateScheduledTask'], 'scheduled_task')},
  [`${W}.CoworkScheduledTasks`]: {members: auditAll(['createScheduledTask', 'updateScheduledTask'], 'scheduled_task')},
  'claude.coworkArtifact.CoworkArtifactBridge': {members: {
    callMcpTool: audit('local_mcp_call'), runScheduledTask: audit('scheduled_task'),
  }},
  // D13: Code Mode cannot be turned on from Desktop.
  [`${W}.ClaudeCode`]: {members: {
    askCodeModeConsent: deny({result: 'unavailable'}),
    closeCodeModeOffer: deny({result: false}),
    patchUserSettings: {filterArgs: 'claudeSettingsPatch'},
    saveUserSettingsText: {filterArgs: 'claudeSettingsText'},
  }},
  // H24: built-in VM prestart is neutralized (Cowork runs on this computer).
  [`${W}.ClaudeVM`]: {members: {
    startVMAhead: deny({result: undefined}),
    repairsBundleWhenIdle: {rewrite: {result: false}},
  }},
  [`${S}.AppPreferences`]: {members: {
    getPreferences: {rewrite: {after: 'pinnedPreferences'}},
    setPreference: {denyIf: {check: 'pinnedPreferenceWrite'}, deny: {result: undefined}},
    patchCodePreferences: {filterArgs: 'pinnedCodePreferences'},
  }},
};

// Non-EIPC channels, by exact name (ipcMain, webContents.ipc, ServiceWorkerMain.ipc).
const channels = {
  'web-store:call': deny({throw: extensionsUnavailable}),
  'extension-host:invoke': deny({throw: extensionsUnavailable}),
  'extension-host:listen': deny({result: null}),
  'extension-host:installed': deny({result: null}),
  'extension-host:port-to-host': deny({result: null}),
  'extension-host:event-ack': deny({result: null}),
  'extension-host:report-again': deny({result: null}),
  'extension-host:serves-page': deny({result: false}),
  // ArtifactHostTools: claude.ai artifacts would get local MCP and browser tools.
  'claude-page:host-tools-hello': deny({result: null}),
  // D14: artifact app windows keep tiers 1–2; full-access (tier 3) is refused.
  'artifact-app:node-apis-call': {denyIf: {check: 'artifactFullAccess'}, deny: {shape: 'artifactNodeApiRefused'}},
  // Chat's local MCP connection is a core feature: record the server name only.
  'connect-to-mcp-server': audit('local_mcp_connect', {arg: 0, as: 'server'}),
};

// Preferences the page sees and may write; main reads its own file.
const preferences = {chromeExtensionEnabled: false, coworkPreferredBrowser: 'built_in'};

// Session preload scripts that only serve browser extensions and the Web Store.
const deniedPreloadIds = ['extension-host-worker', 'extension-host-page', 'web-store-page'];

// Every interface reviewed for 18.35363.2. Channels of any other interface
// still pass, but are recorded once (eipc_unknown_interface) for review.
const reviewedInterfaces = [
  'claude.artifactAppWindow.ArtifactAppPage', 'claude.artifactApps.ArtifactApps', 'claude.artifactShell.ArtifactShellTransport',
  'claude.buddy.Buddy', 'claude.buddy.BuddyBleTransport', 'claude.coworkArtifact.CoworkArtifactBridge', 'claude.dapperFinch.DapperFinch',
  'claude.designPdf.DesignPdf', 'claude.engineSurface.EngineSurface', 'claude.fizzyFrost.FizzyFrost', 'claude.foamyTrinket.FoamyTrinket',
  'claude.goofyStar.GoofyStar', 'claude.hushedHeron.HushedHeron', 'claude.hybrid.DesktopIntl',
  'claude.internal.computerUse.CuWatchRecordChooser', 'claude.internal.computerUse.CuWatchRecordPill', 'claude.internal.findInPage.FindInPage',
  'claude.internal.localExecConsent.LocalExecConsent', 'claude.internal.sableOtter.SableOtterHud', 'claude.internal.ui.AboutWindow',
  'claude.internal.ui.ConfigTemplateExport', 'claude.internal.ui.MainWindowTitleBar', 'claude.internal.ui.QuickWindow',
  'claude.mcpAppView.McpAppViewBridge', 'claude.officeAddin.OfficeAddinFiles', 'claude.paneExtensions.PaneExtensions',
  'claude.pluginResources.PlacedPlugins', 'claude.pluginResources.PluginResources', 'claude.quietLantern.QuietLantern',
  ...['AppConfig', 'AppFeatures', 'AppPreferences', 'ClaudeAiImport', 'Custom3pApiKeySignIn', 'Custom3pGatewaySpendLimits',
    'Custom3pHelperRun', 'Custom3pSetup', 'Custom3pUsage', 'DesignSystems', 'DesktopInfo', 'Extensions', 'FilePickers',
    'GlobalShortcut', 'HistoryImport', 'MCP', 'SessionStatusText', 'Startup', 'SupportBundle', 'WakeScheduler'].map(name => `${S}.${name}`),
  'claude.simulator.Simulator', 'claude.skills.Skills', 'claude.telemetry.LeanReloadQuery', 'claude.telemetry.PrintCallReporter',
  'claude.telemetry.RendererMemoryReporter',
  ...['Account', 'AgentModeFeedback', 'Auth', 'AutoUpdater', 'BrowserNavigation', 'BuddyRemoteFeed', 'CCDScheduledTasks', 'CedarLedger',
    'ChromeExtension', 'ClaudeCode', 'ClaudeVM', 'CliSessionImport', 'CloudMove', 'ComputerUseLivePreview', 'ComputerUseTcc',
    'ContentStampReporter', 'CoworkArtifacts', 'CoworkFeedback', 'CoworkFilePreview', 'CoworkMemory', 'CoworkScheduledTasks',
    'CoworkSpaces', 'CoworkStorage', 'CoworkUserFiles', 'CustomPlugins', 'DeepLink', 'DesktopNotifications', 'DeviceRegistry',
    'DeviceStorage', 'Dictation', 'DocumentFunnel', 'FileSystem', 'FindInPageProvider', 'ForgeState', 'FramebufferPreview', 'GitState',
    'Gorse', 'GrandPrix', 'LateBranchHint', 'Launch', 'LimitAutoResume', 'LocalAgentModeSessions', 'LocalPlugins',
    'LocalSessionEnvironment', 'LocalSessionPresets', 'LocalSessions', 'ManagedConfig', 'McpAppViews', 'MenuEvents', 'Navigation',
    'OsEntryPlaces', 'OsOpenHandlers', 'PagePopups', 'PlanUsage', 'PluginBridgeMcp', 'QuickEntry', 'RemoteControlServing', 'Resources',
    'SessionPopouts', 'SourceBranchPrefetch', 'Toast', 'ViolinFret', 'WebBuild', 'WindowControl', 'WindowLayout',
    'WindowState'].map(name => `${W}.${name}`),
  'claude.windowVibrancy.WindowVibrancy',
];

// Decisions the user made (plan §11) that must never degrade to 'pass'.
const required = {
  denied: [
    `${W}.RemoteControlServing.requestEnable`, `${W}.RemoteControlServing.requestServeGrantedFolder`,
    `${W}.DeviceRegistry.signSessionCall`, `${W}.DeviceRegistry.notifyRegistered`,
    `${W}.LocalAgentModeSessions.reattachRemoteSessionFolders`, `${W}.LocalAgentModeSessions.browseAndGrantRemoteSessionFolder`,
    `${W}.Launch.serveRemoteBrowserSession`, `${W}.LocalAgentModeSessions.stageRemoteSessionAttachmentsViaFilesApi`,
    `${W}.LocalAgentModeSessions.stageRemoteSessionAttachmentsWithEarlyUploads`, `${W}.LocalAgentModeSessions.uploadRemoteAttachmentsToFilesApi`,
    `${W}.LocalAgentModeSessions.uploadRemoteAttachmentsWithEarlyUploads`, `${W}.LocalAgentModeSessions.startEarlyRemoteAttachmentUpload`,
    `${W}.ChromeExtension.restartChrome`, `${W}.ChromeExtension.installExtension`, `${W}.ChromeExtension.launchBrowser`,
    `${S}.Extensions.installFromDirectory`, 'claude.paneExtensions.PaneExtensions.activatePaneExtension',
    'claude.artifactApps.ArtifactApps.installFromPage', `${W}.ClaudeCode.askCodeModeConsent`,
    'claude.fizzyFrost.FizzyFrost.start', 'claude.quietLantern.QuietLantern.answer',
    `${W}.LocalSessions.testSSHConnection`, `${W}.LocalSessions.probeSSHConnection`, `${W}.LocalSessions.setSSHConfigs`,
    `${W}.LocalSessions.createSSHCommandHost`, `${W}.LocalSessions.canStartWslSession`,
    `${W}.Launch.importChromeLogins`, `${W}.Launch.listChromeImportSites`,
    'claude.officeAddin.OfficeAddinFiles.queuePorterHandoff', 'claude.officeAddin.OfficeAddinFiles.downloadAndQueuePorterHandoff',
    'claude.officeAddin.OfficeAddinFiles.openPorterSessionFile',
  ],
  channels: ['claude-page:host-tools-hello', 'web-store:call', 'extension-host:invoke'],
};

module.exports = {schema: 1, namespaces, classes, channels, preferences, deniedPreloadIds, reviewedInterfaces, required};
