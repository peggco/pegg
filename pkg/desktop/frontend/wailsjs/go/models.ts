export namespace acpclient {
	
	export class AttachmentInfo {
	    name?: string;
	    mediaType?: string;
	    type?: string;
	    size?: number;
	    path?: string;
	
	    static createFrom(source: any = {}) {
	        return new AttachmentInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.mediaType = source["mediaType"];
	        this.type = source["type"];
	        this.size = source["size"];
	        this.path = source["path"];
	    }
	}
	export class CommandRequest {
	    _meta?: Record<string, any>;
	    sessionId: string;
	    name: string;
	    args: string;
	
	    static createFrom(source: any = {}) {
	        return new CommandRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.sessionId = source["sessionId"];
	        this.name = source["name"];
	        this.args = source["args"];
	    }
	}
	export class CommandResult {
	    _meta?: Record<string, any>;
	    output?: string;
	    agentId?: string;
	    title?: string;
	    usage?: command.UsageCard;
	    copy?: string;
	
	    static createFrom(source: any = {}) {
	        return new CommandResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.output = source["output"];
	        this.agentId = source["agentId"];
	        this.title = source["title"];
	        this.usage = this.convertValues(source["usage"], command.UsageCard);
	        this.copy = source["copy"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ModelInfo {
	    id: string;
	    name?: string;
	    owned_by?: string;
	
	    static createFrom(source: any = {}) {
	        return new ModelInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.owned_by = source["owned_by"];
	    }
	}
	export class ModelEntry {
	    provider: string;
	    model: ModelInfo;
	    reasoningEfforts?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ModelEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.model = this.convertValues(source["model"], ModelInfo);
	        this.reasoningEfforts = source["reasoningEfforts"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class ModelListResult {
	    models: ModelEntry[];
	    preferred?: ModelEntry;
	    decisionModels?: ModelEntry[];
	
	    static createFrom(source: any = {}) {
	        return new ModelListResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.models = this.convertValues(source["models"], ModelEntry);
	        this.preferred = this.convertValues(source["preferred"], ModelEntry);
	        this.decisionModels = this.convertValues(source["decisionModels"], ModelEntry);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PeggCapabilities {
	    ask?: boolean;
	    permissions?: boolean;
	    models?: boolean;
	    commands?: boolean;
	    attachments?: boolean;
	    diffs?: boolean;
	    plan?: boolean;
	    history?: boolean;
	    terminals?: boolean;
	    elicitation?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PeggCapabilities(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ask = source["ask"];
	        this.permissions = source["permissions"];
	        this.models = source["models"];
	        this.commands = source["commands"];
	        this.attachments = source["attachments"];
	        this.diffs = source["diffs"];
	        this.plan = source["plan"];
	        this.history = source["history"];
	        this.terminals = source["terminals"];
	        this.elicitation = source["elicitation"];
	    }
	}
	export class QueueAttachment {
	    name: string;
	    mediaType?: string;
	    type?: string;
	    size?: number;
	    path?: string;
	    data?: string;
	    text?: string;
	
	    static createFrom(source: any = {}) {
	        return new QueueAttachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.mediaType = source["mediaType"];
	        this.type = source["type"];
	        this.size = source["size"];
	        this.path = source["path"];
	        this.data = source["data"];
	        this.text = source["text"];
	    }
	}
	export class QueueItem {
	    id: string;
	    text: string;
	    attachments?: AttachmentInfo[];
	    createdAt?: string;
	
	    static createFrom(source: any = {}) {
	        return new QueueItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.text = source["text"];
	        this.attachments = this.convertValues(source["attachments"], AttachmentInfo);
	        this.createdAt = source["createdAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class STTResult {
	    _meta?: Record<string, any>;
	    text: string;
	    provider?: string;
	    model?: string;
	
	    static createFrom(source: any = {}) {
	        return new STTResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.text = source["text"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	    }
	}
	export class SessionForkResult {
	    _meta?: Record<string, any>;
	    sessionId: string;
	    title?: string;
	    parentId?: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionForkResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.sessionId = source["sessionId"];
	        this.title = source["title"];
	        this.parentId = source["parentId"];
	    }
	}
	export class SessionHistoryResult {
	    _meta?: Record<string, any>;
	    oldestSeq: number;
	    hasMore: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SessionHistoryResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.oldestSeq = source["oldestSeq"];
	        this.hasMore = source["hasMore"];
	    }
	}
	export class SessionPromptResult {
	    _meta?: Record<string, any>;
	    stopReason: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionPromptResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.stopReason = source["stopReason"];
	    }
	}
	export class SessionQueueItem {
	    id: string;
	    text: string;
	    attachments?: QueueAttachment[];
	
	    static createFrom(source: any = {}) {
	        return new SessionQueueItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.text = source["text"];
	        this.attachments = this.convertValues(source["attachments"], QueueAttachment);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SessionRevertResult {
	    _meta?: Record<string, any>;
	    removed: number;
	    snapshotId?: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionRevertResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.removed = source["removed"];
	        this.snapshotId = source["snapshotId"];
	    }
	}
	export class SessionUndoRevertResult {
	    _meta?: Record<string, any>;
	    restored: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SessionUndoRevertResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.restored = source["restored"];
	    }
	}
	export class SlashCommand {
	    _meta?: Record<string, any>;
	    name: string;
	    description?: string;
	    // Go type: struct { Hint string "json:\"hint\"" }
	    input?: any;
	
	    static createFrom(source: any = {}) {
	        return new SlashCommand(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this._meta = source["_meta"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.input = this.convertValues(source["input"], Object);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace binary {
	
	export class Status {
	    found: boolean;
	    path?: string;
	    version?: string;
	    source?: string;
	    managed?: boolean;
	    offline?: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.found = source["found"];
	        this.path = source["path"];
	        this.version = source["version"];
	        this.source = source["source"];
	        this.managed = source["managed"];
	        this.offline = source["offline"];
	        this.error = source["error"];
	    }
	}

}

export namespace command {
	
	export class UsageLimitWindow {
	    window: string;
	    percent: number;
	
	    static createFrom(source: any = {}) {
	        return new UsageLimitWindow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.window = source["window"];
	        this.percent = source["percent"];
	    }
	}
	export class UsageLimits {
	    windows?: UsageLimitWindow[];
	
	    static createFrom(source: any = {}) {
	        return new UsageLimits(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.windows = this.convertValues(source["windows"], UsageLimitWindow);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class UsageCard {
	    provider?: string;
	    model?: string;
	    inputTokens: number;
	    outputTokens: number;
	    totalTokens: number;
	    cost: number;
	    contextUsed: number;
	    contextWindow: number;
	    contextPercent: number;
	    limits?: UsageLimits;
	
	    static createFrom(source: any = {}) {
	        return new UsageCard(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.inputTokens = source["inputTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.totalTokens = source["totalTokens"];
	        this.cost = source["cost"];
	        this.contextUsed = source["contextUsed"];
	        this.contextWindow = source["contextWindow"];
	        this.contextPercent = source["contextPercent"];
	        this.limits = source["limits"] ? new UsageLimits(source["limits"]) : undefined;
	    }
	}

}

export namespace main {
	
	export class ProviderSetupInfo {
	    configured: boolean;
	    dismissed: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ProviderSetupInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.configured = source["configured"];
	        this.dismissed = source["dismissed"];
	    }
	}
	export class BootstrapInfo {
	    platform: string;
	    arch: string;
	    version: string;
	    home: string;
	    prefs: prefs.Prefs;
	    themes: themes.Theme[];
	    binary: binary.Status;
	    selfUpdate: selfupdate.Status;
	    defaultWorkspace: string;
	    workspace: string;
	    logPath: string;
	    language: string;
	    nativeTitlebar: boolean;
	    providerSetup: ProviderSetupInfo;
	
	    static createFrom(source: any = {}) {
	        return new BootstrapInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.platform = source["platform"];
	        this.arch = source["arch"];
	        this.version = source["version"];
	        this.home = source["home"];
	        this.prefs = this.convertValues(source["prefs"], prefs.Prefs);
	        this.themes = this.convertValues(source["themes"], themes.Theme);
	        this.binary = this.convertValues(source["binary"], binary.Status);
	        this.selfUpdate = this.convertValues(source["selfUpdate"], selfupdate.Status);
	        this.defaultWorkspace = source["defaultWorkspace"];
	        this.workspace = source["workspace"];
	        this.logPath = source["logPath"];
	        this.language = source["language"];
	        this.nativeTitlebar = source["nativeTitlebar"];
	        this.providerSetup = this.convertValues(source["providerSetup"], ProviderSetupInfo);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CatalogEntry {
	    kind: string;
	    id: string;
	    name: string;
	    description?: string;
	    source: string;
	    url?: string;
	    license?: string;
	    official: boolean;
	    tags?: string[];
	    version?: string;
	    transport?: string;
	    transports?: string[];
	    capabilities?: string[];
	    platforms?: string[];
	    repository?: string;
	    homepage?: string;
	    requiredEnv?: string[];
	    skillId?: string;
	    installedVersion?: string;
	    updateAvailable?: boolean;
	    configJSON?: string;
	    installCommand?: string;
	    readmeSource?: string;
	    peggRequirement?: string;
	    protocolRequirement?: number;
	    compatibilityWarnings?: string[];
	
	    static createFrom(source: any = {}) {
	        return new CatalogEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.source = source["source"];
	        this.url = source["url"];
	        this.license = source["license"];
	        this.official = source["official"];
	        this.tags = source["tags"];
	        this.version = source["version"];
	        this.transport = source["transport"];
	        this.transports = source["transports"];
	        this.capabilities = source["capabilities"];
	        this.platforms = source["platforms"];
	        this.repository = source["repository"];
	        this.homepage = source["homepage"];
	        this.requiredEnv = source["requiredEnv"];
	        this.skillId = source["skillId"];
	        this.installedVersion = source["installedVersion"];
	        this.updateAvailable = source["updateAvailable"];
	        this.configJSON = source["configJSON"];
	        this.installCommand = source["installCommand"];
	        this.readmeSource = source["readmeSource"];
	        this.peggRequirement = source["peggRequirement"];
	        this.protocolRequirement = source["protocolRequirement"];
	        this.compatibilityWarnings = source["compatibilityWarnings"];
	    }
	}
	export class CatalogInstalled {
	    skills: string[];
	    mcp: string[];
	    plugins: string[];
	
	    static createFrom(source: any = {}) {
	        return new CatalogInstalled(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.skills = source["skills"];
	        this.mcp = source["mcp"];
	        this.plugins = source["plugins"];
	    }
	}
	export class CatalogItem {
	    kind: string;
	    id: string;
	    name: string;
	    description?: string;
	    source: string;
	    url?: string;
	    license?: string;
	    official: boolean;
	    tags?: string[];
	    version?: string;
	    transport?: string;
	    transports?: string[];
	    capabilities?: string[];
	    platforms?: string[];
	    repository?: string;
	    homepage?: string;
	    requiredEnv?: string[];
	    skillId?: string;
	    installedVersion?: string;
	    updateAvailable?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CatalogItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	        this.source = source["source"];
	        this.url = source["url"];
	        this.license = source["license"];
	        this.official = source["official"];
	        this.tags = source["tags"];
	        this.version = source["version"];
	        this.transport = source["transport"];
	        this.transports = source["transports"];
	        this.capabilities = source["capabilities"];
	        this.platforms = source["platforms"];
	        this.repository = source["repository"];
	        this.homepage = source["homepage"];
	        this.requiredEnv = source["requiredEnv"];
	        this.skillId = source["skillId"];
	        this.installedVersion = source["installedVersion"];
	        this.updateAvailable = source["updateAvailable"];
	    }
	}
	export class CatalogMutationResult {
	    name?: string;
	    path?: string;
	    restartRequired?: boolean;
	    commands?: acpclient.SlashCommand[];
	    warnings?: string[];
	    catalogVersion?: string;
	    installedVersion?: string;
	
	    static createFrom(source: any = {}) {
	        return new CatalogMutationResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.restartRequired = source["restartRequired"];
	        this.commands = this.convertValues(source["commands"], acpclient.SlashCommand);
	        this.warnings = source["warnings"];
	        this.catalogVersion = source["catalogVersion"];
	        this.installedVersion = source["installedVersion"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CatalogSearchResult {
	    items: CatalogItem[];
	    nextCursor?: number;
	
	    static createFrom(source: any = {}) {
	        return new CatalogSearchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], CatalogItem);
	        this.nextCursor = source["nextCursor"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class CompactionSettings {
	    enabled: boolean;
	    strategies: string[];
	    allStrategies: string[];
	    threshold: number;
	    maxMessages: number;
	    maxToolOutputChars: number;
	
	    static createFrom(source: any = {}) {
	        return new CompactionSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.strategies = source["strategies"];
	        this.allStrategies = source["allStrategies"];
	        this.threshold = source["threshold"];
	        this.maxMessages = source["maxMessages"];
	        this.maxToolOutputChars = source["maxToolOutputChars"];
	    }
	}
	export class ConnectStatus {
	    state: string;
	    pid?: number;
	    startedAt?: string;
	    error?: string;
	    logs: string[];
	
	    static createFrom(source: any = {}) {
	        return new ConnectStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.pid = source["pid"];
	        this.startedAt = source["startedAt"];
	        this.error = source["error"];
	        this.logs = source["logs"];
	    }
	}
	export class ConnectSettings {
	    enabled: boolean;
	    token?: string;
	    clearToken?: boolean;
	    tokenMasked: string;
	    hasToken: boolean;
	    deviceName: string;
	    deviceId: string;
	    publicKey: string;
	    autoApprove: boolean;
	    maxConcurrency: number;
	    responseTimeout: number;
	    allowedMethods: string[];
	    status: ConnectStatus;
	
	    static createFrom(source: any = {}) {
	        return new ConnectSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.token = source["token"];
	        this.clearToken = source["clearToken"];
	        this.tokenMasked = source["tokenMasked"];
	        this.hasToken = source["hasToken"];
	        this.deviceName = source["deviceName"];
	        this.deviceId = source["deviceId"];
	        this.publicKey = source["publicKey"];
	        this.autoApprove = source["autoApprove"];
	        this.maxConcurrency = source["maxConcurrency"];
	        this.responseTimeout = source["responseTimeout"];
	        this.allowedMethods = source["allowedMethods"];
	        this.status = this.convertValues(source["status"], ConnectStatus);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PluginSettingAction {
	    id: string;
	    label: string;
	    description?: string;
	    confirm?: boolean;
	    fields?: PluginSettingField[];
	
	    static createFrom(source: any = {}) {
	        return new PluginSettingAction(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.description = source["description"];
	        this.confirm = source["confirm"];
	        this.fields = this.convertValues(source["fields"], PluginSettingField);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PluginSettingField {
	    id: string;
	    label?: string;
	    placeholder?: string;
	    value?: string;
	    secret?: boolean;
	    required?: boolean;
	    options?: string[];
	
	    static createFrom(source: any = {}) {
	        return new PluginSettingField(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.label = source["label"];
	        this.placeholder = source["placeholder"];
	        this.value = source["value"];
	        this.secret = source["secret"];
	        this.required = source["required"];
	        this.options = source["options"];
	    }
	}
	export class PluginSettingItem {
	    id?: string;
	    title: string;
	    detail?: string;
	    badge?: string;
	    disabled?: boolean;
	    fields?: PluginSettingField[];
	    action?: string;
	    column?: string;
	    meta?: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new PluginSettingItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.detail = source["detail"];
	        this.badge = source["badge"];
	        this.disabled = source["disabled"];
	        this.fields = this.convertValues(source["fields"], PluginSettingField);
	        this.action = source["action"];
	        this.column = source["column"];
	        this.meta = source["meta"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PluginSettingSection {
	    title: string;
	    kind?: string;
	    items: PluginSettingItem[];
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new PluginSettingSection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.kind = source["kind"];
	        this.items = this.convertValues(source["items"], PluginSettingItem);
	        this.note = source["note"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PluginSettingMetric {
	    label: string;
	    value: string;
	    detail?: string;
	    badge?: string;
	
	    static createFrom(source: any = {}) {
	        return new PluginSettingMetric(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.label = source["label"];
	        this.value = source["value"];
	        this.detail = source["detail"];
	        this.badge = source["badge"];
	    }
	}
	export class PluginSettingPage {
	    id: string;
	    title: string;
	    description?: string;
	    owner: string;
	    layout?: string;
	    metrics?: PluginSettingMetric[];
	    sections: PluginSettingSection[];
	    actions: PluginSettingAction[];
	    settings?: PluginSettingField[];
	    saveAction?: string;
	    footer?: string;
	
	    static createFrom(source: any = {}) {
	        return new PluginSettingPage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.description = source["description"];
	        this.owner = source["owner"];
	        this.layout = source["layout"];
	        this.metrics = this.convertValues(source["metrics"], PluginSettingMetric);
	        this.sections = this.convertValues(source["sections"], PluginSettingSection);
	        this.actions = this.convertValues(source["actions"], PluginSettingAction);
	        this.settings = this.convertValues(source["settings"], PluginSettingField);
	        this.saveAction = source["saveAction"];
	        this.footer = source["footer"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DesktopViewState {
	    header?: plugin.ViewLine[];
	    footer?: plugin.ViewLine[];
	    statusLeft?: plugin.ViewSpan[];
	    statusRight?: plugin.ViewSpan[];
	    replaceStatus?: boolean;
	    chatItems?: plugin.ViewFragment[];
	    emptyItems?: plugin.ViewFragment[];
	    placeholder?: string;
	    menuItems?: plugin.ViewMenuItem[];
	    keyBindings?: plugin.ViewKeyBinding[];
	    settingsPages?: PluginSettingPage[];
	
	    static createFrom(source: any = {}) {
	        return new DesktopViewState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.header = this.convertValues(source["header"], plugin.ViewLine);
	        this.footer = this.convertValues(source["footer"], plugin.ViewLine);
	        this.statusLeft = this.convertValues(source["statusLeft"], plugin.ViewSpan);
	        this.statusRight = this.convertValues(source["statusRight"], plugin.ViewSpan);
	        this.replaceStatus = source["replaceStatus"];
	        this.chatItems = this.convertValues(source["chatItems"], plugin.ViewFragment);
	        this.emptyItems = this.convertValues(source["emptyItems"], plugin.ViewFragment);
	        this.placeholder = source["placeholder"];
	        this.menuItems = this.convertValues(source["menuItems"], plugin.ViewMenuItem);
	        this.keyBindings = this.convertValues(source["keyBindings"], plugin.ViewKeyBinding);
	        this.settingsPages = this.convertValues(source["settingsPages"], PluginSettingPage);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ForeverStatus {
	    state: string;
	    url?: string;
	    error?: string;
	    logs: string[];
	    configured: boolean;
	    provider: string;
	
	    static createFrom(source: any = {}) {
	        return new ForeverStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.url = source["url"];
	        this.error = source["error"];
	        this.logs = source["logs"];
	        this.configured = source["configured"];
	        this.provider = source["provider"];
	    }
	}
	export class STTProviderEntry {
	    name: string;
	    configured: boolean;
	    models: string[];
	
	    static createFrom(source: any = {}) {
	        return new STTProviderEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.configured = source["configured"];
	        this.models = source["models"];
	    }
	}
	export class STTSettings {
	    providers: string[];
	    configured: string[];
	    provider: string;
	    model: string;
	    models: string[];
	    modelsByProvider: Record<string, Array<string>>;
	    entries: STTProviderEntry[];
	    recordCommand: string;
	    maxDuration: number;
	
	    static createFrom(source: any = {}) {
	        return new STTSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.providers = source["providers"];
	        this.configured = source["configured"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.models = source["models"];
	        this.modelsByProvider = source["modelsByProvider"];
	        this.entries = this.convertValues(source["entries"], STTProviderEntry);
	        this.recordCommand = source["recordCommand"];
	        this.maxDuration = source["maxDuration"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ModelOption {
	    id: string;
	    name?: string;
	    reasoningEfforts?: string[];
	
	    static createFrom(source: any = {}) {
	        return new ModelOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.reasoningEfforts = source["reasoningEfforts"];
	    }
	}
	export class ProviderOption {
	    name: string;
	    driver?: string;
	    models: ModelOption[];
	
	    static createFrom(source: any = {}) {
	        return new ProviderOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.driver = source["driver"];
	        this.models = this.convertValues(source["models"], ModelOption);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LanguageOption {
	    code: string;
	    label: string;
	
	    static createFrom(source: any = {}) {
	        return new LanguageOption(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.code = source["code"];
	        this.label = source["label"];
	    }
	}
	export class GeneralSettings {
	    provider: string;
	    model: string;
	    reasoningEffort: string;
	    language: string;
	    languages: LanguageOption[];
	    providers: ProviderOption[];
	    stt: STTSettings;
	
	    static createFrom(source: any = {}) {
	        return new GeneralSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.reasoningEffort = source["reasoningEffort"];
	        this.language = source["language"];
	        this.languages = this.convertValues(source["languages"], LanguageOption);
	        this.providers = this.convertValues(source["providers"], ProviderOption);
	        this.stt = this.convertValues(source["stt"], STTSettings);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class HubSkill {
	    name: string;
	    skillId: string;
	    source: string;
	    url: string;
	    license?: string;
	    official: boolean;
	
	    static createFrom(source: any = {}) {
	        return new HubSkill(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.skillId = source["skillId"];
	        this.source = source["source"];
	        this.url = source["url"];
	        this.license = source["license"];
	        this.official = source["official"];
	    }
	}
	export class HubSearchResult {
	    items: HubSkill[];
	    nextCursor?: number;
	
	    static createFrom(source: any = {}) {
	        return new HubSearchResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.items = this.convertValues(source["items"], HubSkill);
	        this.nextCursor = source["nextCursor"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class LoadHistoryRequest {
	    sessionId: string;
	    cwd?: string;
	    beforeSeq: number;
	    limit: number;
	
	    static createFrom(source: any = {}) {
	        return new LoadHistoryRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.cwd = source["cwd"];
	        this.beforeSeq = source["beforeSeq"];
	        this.limit = source["limit"];
	    }
	}
	export class LoadSessionRequest {
	    peggId: string;
	    cwd?: string;
	    title?: string;
	    mode?: string;
	    provider?: string;
	    model?: string;
	
	    static createFrom(source: any = {}) {
	        return new LoadSessionRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.peggId = source["peggId"];
	        this.cwd = source["cwd"];
	        this.title = source["title"];
	        this.mode = source["mode"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	    }
	}
	export class MCPServerInput {
	    name: string;
	    type: string;
	    command: string;
	    args: string[];
	    env: Record<string, string>;
	    url: string;
	    headers: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new MCPServerInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.command = source["command"];
	        this.args = source["args"];
	        this.env = source["env"];
	        this.url = source["url"];
	        this.headers = source["headers"];
	    }
	}
	export class MCPServerSetting {
	    name: string;
	    type: string;
	    command?: string;
	    args?: string[];
	    url?: string;
	    env: number;
	    headers: number;
	
	    static createFrom(source: any = {}) {
	        return new MCPServerSetting(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.type = source["type"];
	        this.command = source["command"];
	        this.args = source["args"];
	        this.url = source["url"];
	        this.env = source["env"];
	        this.headers = source["headers"];
	    }
	}
	export class MemoryModelRef {
	    provider: string;
	    model: string;
	
	    static createFrom(source: any = {}) {
	        return new MemoryModelRef(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.model = source["model"];
	    }
	}
	export class MemorySettings {
	    enabled: boolean;
	    observer?: MemoryModelRef;
	    relevance?: MemoryModelRef;
	    gate: string;
	    threshold: number;
	    contextBudget: number;
	    maxResults: number;
	    consolidate: boolean;
	    entries: number;
	    lastEntry: string;
	
	    static createFrom(source: any = {}) {
	        return new MemorySettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.observer = this.convertValues(source["observer"], MemoryModelRef);
	        this.relevance = this.convertValues(source["relevance"], MemoryModelRef);
	        this.gate = source["gate"];
	        this.threshold = source["threshold"];
	        this.contextBudget = source["contextBudget"];
	        this.maxResults = source["maxResults"];
	        this.consolidate = source["consolidate"];
	        this.entries = source["entries"];
	        this.lastEntry = source["lastEntry"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class NewSessionRequest {
	    cwd: string;
	    mode?: string;
	    provider?: string;
	    model?: string;
	    reasoningEffort?: string;
	
	    static createFrom(source: any = {}) {
	        return new NewSessionRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.cwd = source["cwd"];
	        this.mode = source["mode"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.reasoningEffort = source["reasoningEffort"];
	    }
	}
	export class ToolPermission {
	    name: string;
	    mode: string;
	    group: string;
	
	    static createFrom(source: any = {}) {
	        return new ToolPermission(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.mode = source["mode"];
	        this.group = source["group"];
	    }
	}
	export class PermissionsSettings {
	    default: string;
	    modes: string[];
	    tools: ToolPermission[];
	    judgeProvider: string;
	    judgeModel: string;
	    judgeThreshold: number;
	    defaults: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new PermissionsSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.default = source["default"];
	        this.modes = source["modes"];
	        this.tools = this.convertValues(source["tools"], ToolPermission);
	        this.judgeProvider = source["judgeProvider"];
	        this.judgeModel = source["judgeModel"];
	        this.judgeThreshold = source["judgeThreshold"];
	        this.defaults = source["defaults"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class PluginSetting {
	    name: string;
	    path: string;
	    enabled: boolean;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new PluginSetting(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.enabled = source["enabled"];
	        this.status = source["status"];
	    }
	}
	
	
	
	
	
	export class PluginSettingResult {
	    output?: string;
	    page?: PluginSettingPage;
	
	    static createFrom(source: any = {}) {
	        return new PluginSettingResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.output = source["output"];
	        this.page = this.convertValues(source["page"], PluginSettingPage);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class PromptAttachment {
	    name: string;
	    mediaType: string;
	    data?: string;
	    text?: string;
	    path?: string;
	    size?: number;
	
	    static createFrom(source: any = {}) {
	        return new PromptAttachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.mediaType = source["mediaType"];
	        this.data = source["data"];
	        this.text = source["text"];
	        this.path = source["path"];
	        this.size = source["size"];
	    }
	}
	export class PromptRequest {
	    sessionId: string;
	    text: string;
	    attachments?: PromptAttachment[];
	
	    static createFrom(source: any = {}) {
	        return new PromptRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.text = source["text"];
	        this.attachments = this.convertValues(source["attachments"], PromptAttachment);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ProviderCatalogEntry {
	    name: string;
	    configured: boolean;
	    kind: string;
	    hint: string;
	
	    static createFrom(source: any = {}) {
	        return new ProviderCatalogEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.configured = source["configured"];
	        this.kind = source["kind"];
	        this.hint = source["hint"];
	    }
	}
	
	
	export class QueueAddRequest {
	    sessionId: string;
	    text: string;
	    attachments?: PromptAttachment[];
	
	    static createFrom(source: any = {}) {
	        return new QueueAddRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.text = source["text"];
	        this.attachments = this.convertValues(source["attachments"], PromptAttachment);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class QueueItemRequest {
	    sessionId: string;
	    id: string;
	
	    static createFrom(source: any = {}) {
	        return new QueueItemRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessionId = source["sessionId"];
	        this.id = source["id"];
	    }
	}
	export class QueueRemoveResult {
	    item?: acpclient.SessionQueueItem;
	    queue?: acpclient.QueueItem[];
	
	    static createFrom(source: any = {}) {
	        return new QueueRemoveResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.item = this.convertValues(source["item"], acpclient.SessionQueueItem);
	        this.queue = this.convertValues(source["queue"], acpclient.QueueItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class QueueResult {
	    item?: acpclient.QueueItem;
	    queue?: acpclient.QueueItem[];
	
	    static createFrom(source: any = {}) {
	        return new QueueResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.item = this.convertValues(source["item"], acpclient.QueueItem);
	        this.queue = this.convertValues(source["queue"], acpclient.QueueItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RecommendedDefaults {
	    available: boolean;
	    changes: string[];
	    skipped: string[];
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new RecommendedDefaults(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.changes = source["changes"];
	        this.skipped = source["skipped"];
	        this.error = source["error"];
	    }
	}
	export class RemoveRecentResult {
	    recents: prefs.Recent[];
	    workspace: string;
	
	    static createFrom(source: any = {}) {
	        return new RemoveRecentResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.recents = this.convertValues(source["recents"], prefs.Recent);
	        this.workspace = source["workspace"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RuleSetting {
	    name: string;
	    source: string;
	    path: string;
	    preview: string;
	
	    static createFrom(source: any = {}) {
	        return new RuleSetting(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.source = source["source"];
	        this.path = source["path"];
	        this.preview = source["preview"];
	    }
	}
	
	
	export class SessionInfo {
	    acpId: string;
	    peggId: string;
	    cwd: string;
	    title: string;
	    mode: string;
	    provider: string;
	    model: string;
	    permissionMode: string;
	    reasoningEffort?: string;
	    commands: acpclient.SlashCommand[];
	    historyOldestSeq?: number;
	    historyHasMore?: boolean;
	    queue?: acpclient.QueueItem[];
	
	    static createFrom(source: any = {}) {
	        return new SessionInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.acpId = source["acpId"];
	        this.peggId = source["peggId"];
	        this.cwd = source["cwd"];
	        this.title = source["title"];
	        this.mode = source["mode"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.permissionMode = source["permissionMode"];
	        this.reasoningEffort = source["reasoningEffort"];
	        this.commands = this.convertValues(source["commands"], acpclient.SlashCommand);
	        this.historyOldestSeq = source["historyOldestSeq"];
	        this.historyHasMore = source["historyHasMore"];
	        this.queue = this.convertValues(source["queue"], acpclient.QueueItem);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SessionUsage {
	    prompt_tokens?: number;
	    completion_tokens?: number;
	    total_tokens?: number;
	    cost?: number;
	
	    static createFrom(source: any = {}) {
	        return new SessionUsage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.prompt_tokens = source["prompt_tokens"];
	        this.completion_tokens = source["completion_tokens"];
	        this.total_tokens = source["total_tokens"];
	        this.cost = source["cost"];
	    }
	}
	export class SessionListItem {
	    id: string;
	    title: string;
	    projectDir?: string;
	    provider?: string;
	    model?: string;
	    mode?: string;
	    usage?: SessionUsage;
	    createdAt: string;
	    updatedAt: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionListItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.projectDir = source["projectDir"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	        this.mode = source["mode"];
	        this.usage = this.convertValues(source["usage"], SessionUsage);
	        this.createdAt = source["createdAt"];
	        this.updatedAt = source["updatedAt"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SessionListResult {
	    sessions: SessionListItem[];
	    nextCursor?: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionListResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sessions = this.convertValues(source["sessions"], SessionListItem);
	        this.nextCursor = source["nextCursor"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SessionSettings {
	    acpId: string;
	    peggId: string;
	    title: string;
	    cwd: string;
	    mode: string;
	    provider: string;
	    model: string;
	
	    static createFrom(source: any = {}) {
	        return new SessionSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.acpId = source["acpId"];
	        this.peggId = source["peggId"];
	        this.title = source["title"];
	        this.cwd = source["cwd"];
	        this.mode = source["mode"];
	        this.provider = source["provider"];
	        this.model = source["model"];
	    }
	}
	
	export class SkillSetting {
	    name: string;
	    description: string;
	    source: string;
	    path: string;
	
	    static createFrom(source: any = {}) {
	        return new SkillSetting(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.description = source["description"];
	        this.source = source["source"];
	        this.path = source["path"];
	    }
	}
	export class SystemSettings {
	    appVersion: string;
	    agentVersion: string;
	    platform: string;
	    arch: string;
	    binaryPath: string;
	    binaryVersion: string;
	    binarySource: string;
	    configPath: string;
	    configDir: string;
	    projectDir: string;
	    logPath: string;
	    memoryDir: string;
	    skillsDir: string;
	    rulesDir: string;
	    pluginsDir: string;
	
	    static createFrom(source: any = {}) {
	        return new SystemSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.appVersion = source["appVersion"];
	        this.agentVersion = source["agentVersion"];
	        this.platform = source["platform"];
	        this.arch = source["arch"];
	        this.binaryPath = source["binaryPath"];
	        this.binaryVersion = source["binaryVersion"];
	        this.binarySource = source["binarySource"];
	        this.configPath = source["configPath"];
	        this.configDir = source["configDir"];
	        this.projectDir = source["projectDir"];
	        this.logPath = source["logPath"];
	        this.memoryDir = source["memoryDir"];
	        this.skillsDir = source["skillsDir"];
	        this.rulesDir = source["rulesDir"];
	        this.pluginsDir = source["pluginsDir"];
	    }
	}
	export class SettingsSnapshot {
	    general: GeneralSettings;
	    session: SessionSettings;
	    compaction: CompactionSettings;
	    permissions: PermissionsSettings;
	    memory: MemorySettings;
	    system: SystemSettings;
	    pluginsEnabled: boolean;
	    mcp: MCPServerSetting[];
	    skills: SkillSetting[];
	    rules: RuleSetting[];
	    plugins: PluginSetting[];
	
	    static createFrom(source: any = {}) {
	        return new SettingsSnapshot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.general = this.convertValues(source["general"], GeneralSettings);
	        this.session = this.convertValues(source["session"], SessionSettings);
	        this.compaction = this.convertValues(source["compaction"], CompactionSettings);
	        this.permissions = this.convertValues(source["permissions"], PermissionsSettings);
	        this.memory = this.convertValues(source["memory"], MemorySettings);
	        this.system = this.convertValues(source["system"], SystemSettings);
	        this.pluginsEnabled = source["pluginsEnabled"];
	        this.mcp = this.convertValues(source["mcp"], MCPServerSetting);
	        this.skills = this.convertValues(source["skills"], SkillSetting);
	        this.rules = this.convertValues(source["rules"], RuleSetting);
	        this.plugins = this.convertValues(source["plugins"], PluginSetting);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SkillMutationResult {
	    name?: string;
	    path?: string;
	    commands?: acpclient.SlashCommand[];
	
	    static createFrom(source: any = {}) {
	        return new SkillMutationResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.commands = this.convertValues(source["commands"], acpclient.SlashCommand);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	
	export class TeamProvider {
	    name: string;
	    baseUrl: string;
	    apiKeyMasked: string;
	
	    static createFrom(source: any = {}) {
	        return new TeamProvider(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.baseUrl = source["baseUrl"];
	        this.apiKeyMasked = source["apiKeyMasked"];
	    }
	}
	export class TeamStatus {
	    state: string;
	    url?: string;
	    error?: string;
	    logs: string[];
	    providers: TeamProvider[];
	
	    static createFrom(source: any = {}) {
	        return new TeamStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.url = source["url"];
	        this.error = source["error"];
	        this.logs = source["logs"];
	        this.providers = this.convertValues(source["providers"], TeamProvider);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace plugin {
	
	export class ViewSpan {
	    text: string;
	    style?: string;
	
	    static createFrom(source: any = {}) {
	        return new ViewSpan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.style = source["style"];
	    }
	}
	export class ViewLine {
	    text?: string;
	    spans?: ViewSpan[];
	
	    static createFrom(source: any = {}) {
	        return new ViewLine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.spans = this.convertValues(source["spans"], ViewSpan);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ViewFragment {
	    id?: string;
	    title?: string;
	    badge?: string;
	    style?: string;
	    lines?: ViewLine[];
	    priority?: number;
	
	    static createFrom(source: any = {}) {
	        return new ViewFragment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.badge = source["badge"];
	        this.style = source["style"];
	        this.lines = this.convertValues(source["lines"], ViewLine);
	        this.priority = source["priority"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ViewKeyBinding {
	    id: string;
	    key: string;
	    label: string;
	    description?: string;
	
	    static createFrom(source: any = {}) {
	        return new ViewKeyBinding(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.key = source["key"];
	        this.label = source["label"];
	        this.description = source["description"];
	    }
	}
	
	export class ViewMenuItem {
	    id: string;
	    title: string;
	    detail?: string;
	    badge?: string;
	    disabled?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ViewMenuItem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.detail = source["detail"];
	        this.badge = source["badge"];
	        this.disabled = source["disabled"];
	    }
	}

}

export namespace prefs {
	
	export class Window {
	    width?: number;
	    height?: number;
	    x?: number;
	    y?: number;
	
	    static createFrom(source: any = {}) {
	        return new Window(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.width = source["width"];
	        this.height = source["height"];
	        this.x = source["x"];
	        this.y = source["y"];
	    }
	}
	export class Recent {
	    path: string;
	    name: string;
	    // Go type: time
	    openedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new Recent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.openedAt = this.convertValues(source["openedAt"], null);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class Prefs {
	    theme: string;
	    themeMode: string;
	    workspace: string;
	    recents: Recent[];
	    binaryPath: string;
	    autoDownload: boolean;
	    sendOnEnter: boolean;
	    fontScale: number;
	    sidebarCollapsed: boolean;
	    sidebarWidth: number;
	    sidebarMode: string;
	    layoutMode: string;
	    direction: string;
	    chatHistoryMode: string;
	    lastSession: string;
	    window: Window;
	
	    static createFrom(source: any = {}) {
	        return new Prefs(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.theme = source["theme"];
	        this.themeMode = source["themeMode"];
	        this.workspace = source["workspace"];
	        this.recents = this.convertValues(source["recents"], Recent);
	        this.binaryPath = source["binaryPath"];
	        this.autoDownload = source["autoDownload"];
	        this.sendOnEnter = source["sendOnEnter"];
	        this.fontScale = source["fontScale"];
	        this.sidebarCollapsed = source["sidebarCollapsed"];
	        this.sidebarWidth = source["sidebarWidth"];
	        this.sidebarMode = source["sidebarMode"];
	        this.layoutMode = source["layoutMode"];
	        this.direction = source["direction"];
	        this.chatHistoryMode = source["chatHistoryMode"];
	        this.lastSession = source["lastSession"];
	        this.window = this.convertValues(source["window"], Window);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	

}

export namespace selfupdate {
	
	export class Status {
	    currentVersion: string;
	    latestVersion?: string;
	    state: string;
	    available: boolean;
	    supported: boolean;
	    desktopAvailable: boolean;
	    desktopReady: boolean;
	    ready: boolean;
	    progress: number;
	    error?: string;
	    releaseUrl?: string;
	    targetPath?: string;
	    agentCurrentVersion?: string;
	    agentLatestVersion?: string;
	    agentAvailable: boolean;
	    agentSupported: boolean;
	    agentReady: boolean;
	    agentTargetPath?: string;
	
	    static createFrom(source: any = {}) {
	        return new Status(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.currentVersion = source["currentVersion"];
	        this.latestVersion = source["latestVersion"];
	        this.state = source["state"];
	        this.available = source["available"];
	        this.supported = source["supported"];
	        this.desktopAvailable = source["desktopAvailable"];
	        this.desktopReady = source["desktopReady"];
	        this.ready = source["ready"];
	        this.progress = source["progress"];
	        this.error = source["error"];
	        this.releaseUrl = source["releaseUrl"];
	        this.targetPath = source["targetPath"];
	        this.agentCurrentVersion = source["agentCurrentVersion"];
	        this.agentLatestVersion = source["agentLatestVersion"];
	        this.agentAvailable = source["agentAvailable"];
	        this.agentSupported = source["agentSupported"];
	        this.agentReady = source["agentReady"];
	        this.agentTargetPath = source["agentTargetPath"];
	    }
	}

}

export namespace themes {
	
	export class Theme {
	    name: string;
	    label: string;
	    dark: boolean;
	    tokens: Record<string, string>;
	
	    static createFrom(source: any = {}) {
	        return new Theme(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.label = source["label"];
	        this.dark = source["dark"];
	        this.tokens = source["tokens"];
	    }
	}

}

export namespace workspace {
	
	export class Attachment {
	    id: string;
	    name: string;
	    mediaType: string;
	    size: number;
	    path?: string;
	    data?: string;
	    text?: string;
	
	    static createFrom(source: any = {}) {
	        return new Attachment(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.mediaType = source["mediaType"];
	        this.size = source["size"];
	        this.path = source["path"];
	        this.data = source["data"];
	        this.text = source["text"];
	    }
	}

}

