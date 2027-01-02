export namespace analysis {
	
	export class AIResults {
	    scores: storage.AIScore[];
	    clusters: storage.FaceCluster[];
	    hiddenClusters: storage.FaceCluster[];
	    undescribed: string[];
	
	    static createFrom(source: any = {}) {
	        return new AIResults(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.scores = this.convertValues(source["scores"], storage.AIScore);
	        this.clusters = this.convertValues(source["clusters"], storage.FaceCluster);
	        this.hiddenClusters = this.convertValues(source["hiddenClusters"], storage.FaceCluster);
	        this.undescribed = source["undescribed"];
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
	export class AIScoringStatus {
	    enabled: boolean;
	    plugins: scoring.PluginStatus[];
	    ready: boolean;
	    hasModels: boolean;
	    missingBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new AIScoringStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.plugins = this.convertValues(source["plugins"], scoring.PluginStatus);
	        this.ready = source["ready"];
	        this.hasModels = source["hasModels"];
	        this.missingBytes = source["missingBytes"];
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
	export class AIStorageInfo {
	    modelSizeMB: number;
	    runtimeSizeMB: number;
	    scoresDBSizeMB: number;
	    totalMB: number;
	    modelName: string;
	    runtimeName: string;
	    paidDescriptions: number;
	
	    static createFrom(source: any = {}) {
	        return new AIStorageInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.modelSizeMB = source["modelSizeMB"];
	        this.runtimeSizeMB = source["runtimeSizeMB"];
	        this.scoresDBSizeMB = source["scoresDBSizeMB"];
	        this.totalMB = source["totalMB"];
	        this.modelName = source["modelName"];
	        this.runtimeName = source["runtimeName"];
	        this.paidDescriptions = source["paidDescriptions"];
	    }
	}
	export class AIWeightsConfig {
	    aesthetic: number;
	    sharpness: number;
	    face: number;
	    composition: number;
	
	    static createFrom(source: any = {}) {
	        return new AIWeightsConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.aesthetic = source["aesthetic"];
	        this.sharpness = source["sharpness"];
	        this.face = source["face"];
	        this.composition = source["composition"];
	    }
	}
	export class PhotoAIScore {
	    score?: storage.AIScore;
	    detections: storage.FaceDetection[];
	
	    static createFrom(source: any = {}) {
	        return new PhotoAIScore(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.score = this.convertValues(source["score"], storage.AIScore);
	        this.detections = this.convertValues(source["detections"], storage.FaceDetection);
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
	export class PhotoFace {
	    picture: string;
	    clusterId: number;
	    x: number;
	    y: number;
	    eyes: string;
	
	    static createFrom(source: any = {}) {
	        return new PhotoFace(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.picture = source["picture"];
	        this.clusterId = source["clusterId"];
	        this.x = source["x"];
	        this.y = source["y"];
	        this.eyes = source["eyes"];
	    }
	}
	export class VLMDetailedStatus {
	    state: string;
	    modelName: string;
	    backend: string;
	    uptime: string;
	    available: boolean;
	    hardwareTier: string;
	    setupIssue: string;
	    restartCount: number;
	    inferCount: number;
	    ramUsageMB: number;
	
	    static createFrom(source: any = {}) {
	        return new VLMDetailedStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.modelName = source["modelName"];
	        this.backend = source["backend"];
	        this.uptime = source["uptime"];
	        this.available = source["available"];
	        this.hardwareTier = source["hardwareTier"];
	        this.setupIssue = source["setupIssue"];
	        this.restartCount = source["restartCount"];
	        this.inferCount = source["inferCount"];
	        this.ramUsageMB = source["ramUsageMB"];
	    }
	}
	export class VLMStaleStatus {
	    stale: boolean;
	    staleFolders: string[];
	    currentPrompt: number;
	
	    static createFrom(source: any = {}) {
	        return new VLMStaleStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.stale = source["stale"];
	        this.staleFolders = source["staleFolders"];
	        this.currentPrompt = source["currentPrompt"];
	    }
	}
	export class VLMStatus {
	    state: string;
	    modelName: string;
	    backend: string;
	    uptime: string;
	    available: boolean;
	    hardwareTier: string;
	    setupIssue: string;
	
	    static createFrom(source: any = {}) {
	        return new VLMStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.modelName = source["modelName"];
	        this.backend = source["backend"];
	        this.uptime = source["uptime"];
	        this.available = source["available"];
	        this.hardwareTier = source["hardwareTier"];
	        this.setupIssue = source["setupIssue"];
	    }
	}

}

export namespace app {
	
	export class AIBudget {
	    sourceID: string;
	    source: string;
	    spentUSD: number;
	    limitUSD: number;
	    spentTokens: number;
	    limitTokens: number;
	
	    static createFrom(source: any = {}) {
	        return new AIBudget(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sourceID = source["sourceID"];
	        this.source = source["source"];
	        this.spentUSD = source["spentUSD"];
	        this.limitUSD = source["limitUSD"];
	        this.spentTokens = source["spentTokens"];
	        this.limitTokens = source["limitTokens"];
	    }
	}
	export class AIConsentSample {
	    src: string;
	    width: number;
	    height: number;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new AIConsentSample(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.src = source["src"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.bytes = source["bytes"];
	    }
	}
	export class AIConsentRequest {
	    version: number;
	    name: string;
	    host: string;
	    local: boolean;
	    privacyPage: string;
	    sent: string[];
	    notSent: string[];
	    notes: string[];
	    sample?: AIConsentSample;
	
	    static createFrom(source: any = {}) {
	        return new AIConsentRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.local = source["local"];
	        this.privacyPage = source["privacyPage"];
	        this.sent = source["sent"];
	        this.notSent = source["notSent"];
	        this.notes = source["notes"];
	        this.sample = this.convertValues(source["sample"], AIConsentSample);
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
	
	export class AIModel {
	    id: string;
	    name: string;
	    pictures: string;
	    why: string;
	    priceIn: string;
	    priceOut: string;
	    priceSource: string;
	
	    static createFrom(source: any = {}) {
	        return new AIModel(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.pictures = source["pictures"];
	        this.why = source["why"];
	        this.priceIn = source["priceIn"];
	        this.priceOut = source["priceOut"];
	        this.priceSource = source["priceSource"];
	    }
	}
	export class AIProfileInfo {
	    id: string;
	    name: string;
	    baseURL: string;
	    baseURLFixed: boolean;
	    needsKey: boolean;
	    keyPage: string;
	    privacyPage: string;
	    notes: string[];
	
	    static createFrom(source: any = {}) {
	        return new AIProfileInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.baseURL = source["baseURL"];
	        this.baseURLFixed = source["baseURLFixed"];
	        this.needsKey = source["needsKey"];
	        this.keyPage = source["keyPage"];
	        this.privacyPage = source["privacyPage"];
	        this.notes = source["notes"];
	    }
	}
	export class AIProviderInfo {
	    id: string;
	    profile: string;
	    name: string;
	    host: string;
	    model: string;
	    baseURL: string;
	    plainHTTP: boolean;
	    auth: string;
	    keyState: string;
	    keyHint: string;
	    tested: boolean;
	    consented: boolean;
	    active: boolean;
	    priceIn: string;
	    priceOut: string;
	    priceSource: string;
	    priceDate: string;
	    limitUSD: number;
	    limitTokens: number;
	    spentUSD: number;
	    spentTokens: number;
	    local: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AIProviderInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.profile = source["profile"];
	        this.name = source["name"];
	        this.host = source["host"];
	        this.model = source["model"];
	        this.baseURL = source["baseURL"];
	        this.plainHTTP = source["plainHTTP"];
	        this.auth = source["auth"];
	        this.keyState = source["keyState"];
	        this.keyHint = source["keyHint"];
	        this.tested = source["tested"];
	        this.consented = source["consented"];
	        this.active = source["active"];
	        this.priceIn = source["priceIn"];
	        this.priceOut = source["priceOut"];
	        this.priceSource = source["priceSource"];
	        this.priceDate = source["priceDate"];
	        this.limitUSD = source["limitUSD"];
	        this.limitTokens = source["limitTokens"];
	        this.spentUSD = source["spentUSD"];
	        this.spentTokens = source["spentTokens"];
	        this.local = source["local"];
	    }
	}
	export class AIProviderInput {
	    id: string;
	    profile: string;
	    name: string;
	    baseURL: string;
	    plainHTTP: boolean;
	    auth: string;
	    model: string;
	    priceIn: string;
	    priceOut: string;
	    limitUSD?: number;
	    limitTokens?: number;
	
	    static createFrom(source: any = {}) {
	        return new AIProviderInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.profile = source["profile"];
	        this.name = source["name"];
	        this.baseURL = source["baseURL"];
	        this.plainHTTP = source["plainHTTP"];
	        this.auth = source["auth"];
	        this.model = source["model"];
	        this.priceIn = source["priceIn"];
	        this.priceOut = source["priceOut"];
	        this.limitUSD = source["limitUSD"];
	        this.limitTokens = source["limitTokens"];
	    }
	}
	export class AIProviders {
	    profiles: AIProfileInfo[];
	    providers: AIProviderInfo[];
	    active: string;
	
	    static createFrom(source: any = {}) {
	        return new AIProviders(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.profiles = this.convertValues(source["profiles"], AIProfileInfo);
	        this.providers = this.convertValues(source["providers"], AIProviderInfo);
	        this.active = source["active"];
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
	export class AITestResult {
	    works: boolean;
	    seconds: number;
	    problem: string;
	    kind: string;
	    quote: string;
	
	    static createFrom(source: any = {}) {
	        return new AITestResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.works = source["works"];
	        this.seconds = source["seconds"];
	        this.problem = source["problem"];
	        this.kind = source["kind"];
	        this.quote = source["quote"];
	    }
	}
	export class AIUsageRun {
	    ended: number;
	    kind: string;
	    sourceID: string;
	    source: string;
	    model: string;
	    requests: number;
	    photos: number;
	    inputTokens: number;
	    outputTokens: number;
	    totalTokens: number;
	    costUSD: number;
	    costKnown: boolean;
	    free: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AIUsageRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ended = source["ended"];
	        this.kind = source["kind"];
	        this.sourceID = source["sourceID"];
	        this.source = source["source"];
	        this.model = source["model"];
	        this.requests = source["requests"];
	        this.photos = source["photos"];
	        this.inputTokens = source["inputTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.totalTokens = source["totalTokens"];
	        this.costUSD = source["costUSD"];
	        this.costKnown = source["costKnown"];
	        this.free = source["free"];
	    }
	}
	export class AIUsageLine {
	    kind: string;
	    sourceID: string;
	    source: string;
	    model: string;
	    requests: number;
	    photos: number;
	    inputTokens: number;
	    outputTokens: number;
	    totalTokens: number;
	    costUSD: number;
	    costKnown: boolean;
	    free: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AIUsageLine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.sourceID = source["sourceID"];
	        this.source = source["source"];
	        this.model = source["model"];
	        this.requests = source["requests"];
	        this.photos = source["photos"];
	        this.inputTokens = source["inputTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.totalTokens = source["totalTokens"];
	        this.costUSD = source["costUSD"];
	        this.costKnown = source["costKnown"];
	        this.free = source["free"];
	    }
	}
	export class AIUsage {
	    month: string;
	    months: string[];
	    lines: AIUsageLine[];
	    budgets: AIBudget[];
	    runs: AIUsageRun[];
	    running?: AIUsageLine;
	    lastRun?: AIUsageLine;
	
	    static createFrom(source: any = {}) {
	        return new AIUsage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.month = source["month"];
	        this.months = source["months"];
	        this.lines = this.convertValues(source["lines"], AIUsageLine);
	        this.budgets = this.convertValues(source["budgets"], AIBudget);
	        this.runs = this.convertValues(source["runs"], AIUsageRun);
	        this.running = this.convertValues(source["running"], AIUsageLine);
	        this.lastRun = this.convertValues(source["lastRun"], AIUsageLine);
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
	
	
	export class Contributor {
	    name: string;
	    github: string;
	    role: string;
	    bio: string;
	    avatar: string;
	
	    static createFrom(source: any = {}) {
	        return new Contributor(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.github = source["github"];
	        this.role = source["role"];
	        this.bio = source["bio"];
	        this.avatar = source["avatar"];
	    }
	}
	export class AboutInfo {
	    version: string;
	    goVersion: string;
	    wailsVersion: string;
	    sqliteVersion: string;
	    ffmpegVersion: string;
	    license: string;
	    repo: string;
	    contributors: Contributor[];
	
	    static createFrom(source: any = {}) {
	        return new AboutInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.goVersion = source["goVersion"];
	        this.wailsVersion = source["wailsVersion"];
	        this.sqliteVersion = source["sqliteVersion"];
	        this.ffmpegVersion = source["ffmpegVersion"];
	        this.license = source["license"];
	        this.repo = source["repo"];
	        this.contributors = this.convertValues(source["contributors"], Contributor);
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
	export class AgentAgreement {
	    id: string;
	    name: string;
	    publisher: string;
	    version: string;
	    agreement: string;
	    summary: string;
	    license: string;
	    links: catalog.Link[];
	    downloadMB: number;
	    diskMB: number;
	    folder: string;
	    command: string;
	    needs: string;
	    held: boolean;
	    offered: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AgentAgreement(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.publisher = source["publisher"];
	        this.version = source["version"];
	        this.agreement = source["agreement"];
	        this.summary = source["summary"];
	        this.license = source["license"];
	        this.links = this.convertValues(source["links"], catalog.Link);
	        this.downloadMB = source["downloadMB"];
	        this.diskMB = source["diskMB"];
	        this.folder = source["folder"];
	        this.command = source["command"];
	        this.needs = source["needs"];
	        this.held = source["held"];
	        this.offered = source["offered"];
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
	export class AgentConsent {
	    version: number;
	    name: string;
	    publisher: string;
	    sendsTo: string;
	    sees: string[];
	    canStill: string;
	    stillSends: string;
	    locked: boolean;
	    custom: boolean;
	    unchecked: boolean;
	    storedKeys: boolean;
	    sample?: AIConsentSample;
	
	    static createFrom(source: any = {}) {
	        return new AgentConsent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.name = source["name"];
	        this.publisher = source["publisher"];
	        this.sendsTo = source["sendsTo"];
	        this.sees = source["sees"];
	        this.canStill = source["canStill"];
	        this.stillSends = source["stillSends"];
	        this.locked = source["locked"];
	        this.custom = source["custom"];
	        this.unchecked = source["unchecked"];
	        this.storedKeys = source["storedKeys"];
	        this.sample = this.convertValues(source["sample"], AIConsentSample);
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
	export class AgentInfo {
	    id: string;
	    name: string;
	    publisher: string;
	    sendsTo: string;
	    version: string;
	    state: string;
	    setUp: boolean;
	    held: boolean;
	    offered: boolean;
	    leftovers: boolean;
	    path: string;
	    updated: boolean;
	    tooOld: boolean;
	    newerThanTried: boolean;
	    versionUnknown: boolean;
	    custom: boolean;
	
	    static createFrom(source: any = {}) {
	        return new AgentInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.publisher = source["publisher"];
	        this.sendsTo = source["sendsTo"];
	        this.version = source["version"];
	        this.state = source["state"];
	        this.setUp = source["setUp"];
	        this.held = source["held"];
	        this.offered = source["offered"];
	        this.leftovers = source["leftovers"];
	        this.path = source["path"];
	        this.updated = source["updated"];
	        this.tooOld = source["tooOld"];
	        this.newerThanTried = source["newerThanTried"];
	        this.versionUnknown = source["versionUnknown"];
	        this.custom = source["custom"];
	    }
	}
	export class SystemProbe {
	    OS: string;
	    Arch: string;
	    CPUs: number;
	    RAMMB: number;
	    FDSoftLimit: number;
	    FFmpegReady: boolean;
	    StorageHint: string;
	
	    static createFrom(source: any = {}) {
	        return new SystemProbe(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.OS = source["OS"];
	        this.Arch = source["Arch"];
	        this.CPUs = source["CPUs"];
	        this.RAMMB = source["RAMMB"];
	        this.FDSoftLimit = source["FDSoftLimit"];
	        this.FFmpegReady = source["FFmpegReady"];
	        this.StorageHint = source["StorageHint"];
	    }
	}
	export class AppConfig {
	    maxConnections: number;
	    thumbnailWorkers: number;
	    scannerWorkers: number;
	    serverIdleTimeoutSec: number;
	    cacheDir: string;
	    autoUpdate: string;
	    useNativeSips: boolean;
	    maxCloudCacheMB: number;
	    aiScoringEnabled: boolean;
	    aiProvider: string;
	    importsDir: string;
	    keepAIEngineRunning: boolean;
	    ratingsInXMP: boolean;
	    exportSidecars: boolean;
	    exportLiveVideo: boolean;
	    exportRAW: boolean;
	    exportDatePrefix: boolean;
	    probe: SystemProbe;
	
	    static createFrom(source: any = {}) {
	        return new AppConfig(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.maxConnections = source["maxConnections"];
	        this.thumbnailWorkers = source["thumbnailWorkers"];
	        this.scannerWorkers = source["scannerWorkers"];
	        this.serverIdleTimeoutSec = source["serverIdleTimeoutSec"];
	        this.cacheDir = source["cacheDir"];
	        this.autoUpdate = source["autoUpdate"];
	        this.useNativeSips = source["useNativeSips"];
	        this.maxCloudCacheMB = source["maxCloudCacheMB"];
	        this.aiScoringEnabled = source["aiScoringEnabled"];
	        this.aiProvider = source["aiProvider"];
	        this.importsDir = source["importsDir"];
	        this.keepAIEngineRunning = source["keepAIEngineRunning"];
	        this.ratingsInXMP = source["ratingsInXMP"];
	        this.exportSidecars = source["exportSidecars"];
	        this.exportLiveVideo = source["exportLiveVideo"];
	        this.exportRAW = source["exportRAW"];
	        this.exportDatePrefix = source["exportDatePrefix"];
	        this.probe = this.convertValues(source["probe"], SystemProbe);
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
	export class AssistantChoice {
	    id: string;
	    name: string;
	    description: string;
	
	    static createFrom(source: any = {}) {
	        return new AssistantChoice(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.description = source["description"];
	    }
	}
	export class AssistantModels {
	    models: AssistantChoice[];
	    current: string;
	
	    static createFrom(source: any = {}) {
	        return new AssistantModels(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.models = this.convertValues(source["models"], AssistantChoice);
	        this.current = source["current"];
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
	export class AssistantPrompt {
	    text: string;
	    current: string;
	    selected: string[];
	    mentioned: string[];
	
	    static createFrom(source: any = {}) {
	        return new AssistantPrompt(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.text = source["text"];
	        this.current = source["current"];
	        this.selected = source["selected"];
	        this.mentioned = source["mentioned"];
	    }
	}
	export class AssistantSignIn {
	    methods: AssistantChoice[];
	
	    static createFrom(source: any = {}) {
	        return new AssistantSignIn(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.methods = this.convertValues(source["methods"], AssistantChoice);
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
	export class CacheSizes {
	    thumbnailBytes: number;
	    previewBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new CacheSizes(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.thumbnailBytes = source["thumbnailBytes"];
	        this.previewBytes = source["previewBytes"];
	    }
	}
	export class CloudRunEstimate {
	    id: string;
	    providerID: string;
	    provider: string;
	    host: string;
	    model: string;
	    photos: number;
	    rejected: number;
	    videos: number;
	    groups: number;
	    missingPhotos: number;
	    pickedPhotos: number;
	    shownPhotos: number;
	    allPhotos: number;
	    described: number;
	    otherModel: number;
	    otherText: number;
	    priced: boolean;
	    local: boolean;
	    expectedUSD: number;
	    capUSD: number;
	    expectedTokens: number;
	    capTokens: number;
	    limitUSD: number;
	    monthLeftUSD: number;
	    spentUSD: number;
	    limitTokens: number;
	    monthLeftTokens: number;
	    spentTokens: number;
	    noModels: boolean;
	    stale: number;
	    enough: number;
	    problem: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new CloudRunEstimate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.providerID = source["providerID"];
	        this.provider = source["provider"];
	        this.host = source["host"];
	        this.model = source["model"];
	        this.photos = source["photos"];
	        this.rejected = source["rejected"];
	        this.videos = source["videos"];
	        this.groups = source["groups"];
	        this.missingPhotos = source["missingPhotos"];
	        this.pickedPhotos = source["pickedPhotos"];
	        this.shownPhotos = source["shownPhotos"];
	        this.allPhotos = source["allPhotos"];
	        this.described = source["described"];
	        this.otherModel = source["otherModel"];
	        this.otherText = source["otherText"];
	        this.priced = source["priced"];
	        this.local = source["local"];
	        this.expectedUSD = source["expectedUSD"];
	        this.capUSD = source["capUSD"];
	        this.expectedTokens = source["expectedTokens"];
	        this.capTokens = source["capTokens"];
	        this.limitUSD = source["limitUSD"];
	        this.monthLeftUSD = source["monthLeftUSD"];
	        this.spentUSD = source["spentUSD"];
	        this.limitTokens = source["limitTokens"];
	        this.monthLeftTokens = source["monthLeftTokens"];
	        this.spentTokens = source["spentTokens"];
	        this.noModels = source["noModels"];
	        this.stale = source["stale"];
	        this.enough = source["enough"];
	        this.problem = source["problem"];
	        this.reason = source["reason"];
	    }
	}
	export class CloudRunOptions {
	    forgetPeople: boolean;
	    capUSD: number;
	    capTokens: number;
	
	    static createFrom(source: any = {}) {
	        return new CloudRunOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.forgetPeople = source["forgetPeople"];
	        this.capUSD = source["capUSD"];
	        this.capTokens = source["capTokens"];
	    }
	}
	export class CommandInstall {
	    state: string;
	    path: string;
	    removable: boolean;
	    onPath: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CommandInstall(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.state = source["state"];
	        this.path = source["path"];
	        this.removable = source["removable"];
	        this.onPath = source["onPath"];
	    }
	}
	export class ProgramAllowed {
	    group: string;
	    value: string;
	    choices: string[];
	
	    static createFrom(source: any = {}) {
	        return new ProgramAllowed(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.group = source["group"];
	        this.value = source["value"];
	        this.choices = source["choices"];
	    }
	}
	export class ConnectedProgram {
	    id: string;
	    name: string;
	    program: string;
	    paused: boolean;
	    lastUsed: string;
	    folders: string;
	    picked: string[];
	    rows: ProgramAllowed[];
	
	    static createFrom(source: any = {}) {
	        return new ConnectedProgram(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.program = source["program"];
	        this.paused = source["paused"];
	        this.lastUsed = source["lastUsed"];
	        this.folders = source["folders"];
	        this.picked = source["picked"];
	        this.rows = this.convertValues(source["rows"], ProgramAllowed);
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
	export class ConnectedPrograms {
	    elsewhere: boolean;
	    programs: ConnectedProgram[];
	
	    static createFrom(source: any = {}) {
	        return new ConnectedPrograms(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.elsewhere = source["elsewhere"];
	        this.programs = this.convertValues(source["programs"], ConnectedProgram);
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
	
	export class FaceMerge {
	    into: number;
	    name: string;
	
	    static createFrom(source: any = {}) {
	        return new FaceMerge(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.into = source["into"];
	        this.name = source["name"];
	    }
	}
	export class FoundAgent {
	    id: string;
	    agent: string;
	    name: string;
	    path: string;
	    version: string;
	    tooOld: boolean;
	    newerThanTried: boolean;
	    versionUnknown: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FoundAgent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.agent = source["agent"];
	        this.name = source["name"];
	        this.path = source["path"];
	        this.version = source["version"];
	        this.tooOld = source["tooOld"];
	        this.newerThanTried = source["newerThanTried"];
	        this.versionUnknown = source["versionUnknown"];
	    }
	}
	export class HistoryLine {
	    id: number;
	    at: number;
	    action: string;
	    value: string;
	    kind: string;
	    name: string;
	    model: string;
	
	    static createFrom(source: any = {}) {
	        return new HistoryLine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.at = source["at"];
	        this.action = source["action"];
	        this.value = source["value"];
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.model = source["model"];
	    }
	}
	export class ImportsFolderMove {
	    from: string;
	    to: string;
	
	    static createFrom(source: any = {}) {
	        return new ImportsFolderMove(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	    }
	}
	export class ImportsMoveStatus {
	    moved: ImportsFolderMove[];
	    pendingPhotos: number;
	    pendingBytes: number;
	    targetDir: string;
	    syncProvider: string;
	    problems: string[];
	    running: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ImportsMoveStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.moved = this.convertValues(source["moved"], ImportsFolderMove);
	        this.pendingPhotos = source["pendingPhotos"];
	        this.pendingBytes = source["pendingBytes"];
	        this.targetDir = source["targetDir"];
	        this.syncProvider = source["syncProvider"];
	        this.problems = source["problems"];
	        this.running = source["running"];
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
	export class ImportsStatus {
	    dir: string;
	    isDefault: boolean;
	    exists: boolean;
	    syncProvider: string;
	    problem: string;
	    totalBytes: number;
	    deviceStats: Record<string, number>;
	    devicePaths: Record<string, string>;
	    earlierDirs: string[];
	
	    static createFrom(source: any = {}) {
	        return new ImportsStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.dir = source["dir"];
	        this.isDefault = source["isDefault"];
	        this.exists = source["exists"];
	        this.syncProvider = source["syncProvider"];
	        this.problem = source["problem"];
	        this.totalBytes = source["totalBytes"];
	        this.deviceStats = source["deviceStats"];
	        this.devicePaths = source["devicePaths"];
	        this.earlierDirs = source["earlierDirs"];
	    }
	}
	export class InstructionCheck {
	    kept: string;
	    dropped: string[];
	    localCharacters: number;
	    tokensPerPhoto: number;
	    usdPerThousandPhotos: number;
	    priced: boolean;
	
	    static createFrom(source: any = {}) {
	        return new InstructionCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kept = source["kept"];
	        this.dropped = source["dropped"];
	        this.localCharacters = source["localCharacters"];
	        this.tokensPerPhoto = source["tokensPerPhoto"];
	        this.usdPerThousandPhotos = source["usdPerThousandPhotos"];
	        this.priced = source["priced"];
	    }
	}
	export class MarkMaker {
	    path: string;
	    flag: string;
	    flagBy: string;
	    stars: number;
	    starsBy: string;
	
	    static createFrom(source: any = {}) {
	        return new MarkMaker(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.flag = source["flag"];
	        this.flagBy = source["flagBy"];
	        this.stars = source["stars"];
	        this.starsBy = source["starsBy"];
	    }
	}
	export class MirrorStats {
	    totalMB: number;
	
	    static createFrom(source: any = {}) {
	        return new MirrorStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.totalMB = source["totalMB"];
	    }
	}
	export class OwnAssistantProvider {
	    id: string;
	    name: string;
	    model: string;
	    tested: boolean;
	
	    static createFrom(source: any = {}) {
	        return new OwnAssistantProvider(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.model = source["model"];
	        this.tested = source["tested"];
	    }
	}
	export class OwnAssistant {
	    providers: OwnAssistantProvider[];
	    providerID: string;
	    model: string;
	    sendsTo: string;
	    tested: boolean;
	    agreed: boolean;
	    free: boolean;
	    limitUSD: number;
	    priced: boolean;
	
	    static createFrom(source: any = {}) {
	        return new OwnAssistant(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.providers = this.convertValues(source["providers"], OwnAssistantProvider);
	        this.providerID = source["providerID"];
	        this.model = source["model"];
	        this.sendsTo = source["sendsTo"];
	        this.tested = source["tested"];
	        this.agreed = source["agreed"];
	        this.free = source["free"];
	        this.limitUSD = source["limitUSD"];
	        this.priced = source["priced"];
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
	
	export class PausedCloudRun {
	    canContinue: boolean;
	    priced: boolean;
	    leftUSD: number;
	    leftTokens: number;
	    photos: number;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new PausedCloudRun(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.canContinue = source["canContinue"];
	        this.priced = source["priced"];
	        this.leftUSD = source["leftUSD"];
	        this.leftTokens = source["leftTokens"];
	        this.photos = source["photos"];
	        this.reason = source["reason"];
	    }
	}
	export class ResultMaker {
	    kind: string;
	    name: string;
	    model: string;
	    at: number;
	
	    static createFrom(source: any = {}) {
	        return new ResultMaker(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.name = source["name"];
	        this.model = source["model"];
	        this.at = source["at"];
	    }
	}
	export class PhotoOpinion {
	    overall: number;
	    aesthetic: number;
	    composition: number;
	    sharpness: number;
	    face: number;
	    faces: number;
	    scene: string;
	    description: string;
	    issues: string[];
	    describedBy: string;
	    eyesClosed: number;
	    measured?: ResultMaker;
	    described?: ResultMaker;
	    outdated: boolean;
	
	    static createFrom(source: any = {}) {
	        return new PhotoOpinion(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.overall = source["overall"];
	        this.aesthetic = source["aesthetic"];
	        this.composition = source["composition"];
	        this.sharpness = source["sharpness"];
	        this.face = source["face"];
	        this.faces = source["faces"];
	        this.scene = source["scene"];
	        this.description = source["description"];
	        this.issues = source["issues"];
	        this.describedBy = source["describedBy"];
	        this.eyesClosed = source["eyesClosed"];
	        this.measured = this.convertValues(source["measured"], ResultMaker);
	        this.described = this.convertValues(source["described"], ResultMaker);
	        this.outdated = source["outdated"];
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
	export class PhotoDetails {
	    path: string;
	    name: string;
	    folder: string;
	    size: number;
	    width: number;
	    height: number;
	    takenAt: string;
	    dateFromFile: boolean;
	    camera: string;
	    lens: string;
	    iso: string;
	    aperture: string;
	    shutter: string;
	    ratingFile: string;
	    ai?: PhotoOpinion;
	
	    static createFrom(source: any = {}) {
	        return new PhotoDetails(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.name = source["name"];
	        this.folder = source["folder"];
	        this.size = source["size"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.takenAt = source["takenAt"];
	        this.dateFromFile = source["dateFromFile"];
	        this.camera = source["camera"];
	        this.lens = source["lens"];
	        this.iso = source["iso"];
	        this.aperture = source["aperture"];
	        this.shutter = source["shutter"];
	        this.ratingFile = source["ratingFile"];
	        this.ai = this.convertValues(source["ai"], PhotoOpinion);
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
	export class PhotoInfo {
	    path: string;
	    takenAt: string;
	    dateFromFile: boolean;
	    width: number;
	    height: number;
	    orientation: number;
	
	    static createFrom(source: any = {}) {
	        return new PhotoInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.takenAt = source["takenAt"];
	        this.dateFromFile = source["dateFromFile"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.orientation = source["orientation"];
	    }
	}
	
	
	export class ProgramConsent {
	    version: number;
	    sees: string[];
	    notes: string[];
	
	    static createFrom(source: any = {}) {
	        return new ProgramConsent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.version = source["version"];
	        this.sees = source["sees"];
	        this.notes = source["notes"];
	    }
	}
	export class ProgramEntry {
	    kind: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new ProgramEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.text = source["text"];
	    }
	}
	export class PromptPreview {
	    system: string;
	    yours: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new PromptPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.system = source["system"];
	        this.yours = source["yours"];
	        this.message = source["message"];
	    }
	}
	export class RecentShoot {
	    path: string;
	    photos: number;
	    date: string;
	    cover: string;
	
	    static createFrom(source: any = {}) {
	        return new RecentShoot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.photos = source["photos"];
	        this.date = source["date"];
	        this.cover = source["cover"];
	    }
	}
	
	export class RunLine {
	    id: number;
	    kind: string;
	    folder: string;
	    at: number;
	    outcome: string;
	    photos: number;
	    source: string;
	    name: string;
	    model: string;
	    costUSD: number;
	    costKnown: boolean;
	    tokens: number;
	    countedLater: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RunLine(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.folder = source["folder"];
	        this.at = source["at"];
	        this.outcome = source["outcome"];
	        this.photos = source["photos"];
	        this.source = source["source"];
	        this.name = source["name"];
	        this.model = source["model"];
	        this.costUSD = source["costUSD"];
	        this.costKnown = source["costKnown"];
	        this.tokens = source["tokens"];
	        this.countedLater = source["countedLater"];
	    }
	}

}

export namespace assistant {
	
	export class ProposalEvent {
	    turn: number;
	    run: number;
	    picks: number;
	    rejects: number;
	    ratings: number;
	    yours: number;
	    changed: number;
	    state: string;
	    applied?: number;
	    marked?: number;
	
	    static createFrom(source: any = {}) {
	        return new ProposalEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.turn = source["turn"];
	        this.run = source["run"];
	        this.picks = source["picks"];
	        this.rejects = source["rejects"];
	        this.ratings = source["ratings"];
	        this.yours = source["yours"];
	        this.changed = source["changed"];
	        this.state = source["state"];
	        this.applied = source["applied"];
	        this.marked = source["marked"];
	    }
	}
	export class RequestEvent {
	    turn: number;
	    id: string;
	    title: string;
	    reason?: string;
	    state: string;
	    outcome?: string;
	    kind: string;
	    folder: string;
	    files?: string[];
	    scope?: string;
	    people?: number[];
	    value?: string;
	    name?: string;
	    from?: string;
	    made?: string;
	    ends?: string;
	
	    static createFrom(source: any = {}) {
	        return new RequestEvent(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.turn = source["turn"];
	        this.id = source["id"];
	        this.title = source["title"];
	        this.reason = source["reason"];
	        this.state = source["state"];
	        this.outcome = source["outcome"];
	        this.kind = source["kind"];
	        this.folder = source["folder"];
	        this.files = source["files"];
	        this.scope = source["scope"];
	        this.people = source["people"];
	        this.value = source["value"];
	        this.name = source["name"];
	        this.from = source["from"];
	        this.made = source["made"];
	        this.ends = source["ends"];
	    }
	}

}

export namespace catalog {
	
	export class Link {
	    title: string;
	    url: string;
	
	    static createFrom(source: any = {}) {
	        return new Link(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.title = source["title"];
	        this.url = source["url"];
	    }
	}

}

export namespace cloudsource {
	
	export class Album {
	    id: string;
	    title: string;
	    mediaCount: number;
	    coverURL: string;
	    // Go type: time
	    updatedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new Album(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.mediaCount = source["mediaCount"];
	        this.coverURL = source["coverURL"];
	        this.updatedAt = this.convertValues(source["updatedAt"], null);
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
	export class CacheStats {
	    totalBytes: number;
	    albumCount: number;
	    limitBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new CacheStats(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.totalBytes = source["totalBytes"];
	        this.albumCount = source["albumCount"];
	        this.limitBytes = source["limitBytes"];
	    }
	}
	export class CachedAlbum {
	    providerID: string;
	    albumID: string;
	    albumTitle: string;
	    sizeBytes: number;
	    fileCount: number;
	    // Go type: time
	    syncedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new CachedAlbum(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.providerID = source["providerID"];
	        this.albumID = source["albumID"];
	        this.albumTitle = source["albumTitle"];
	        this.sizeBytes = source["sizeBytes"];
	        this.fileCount = source["fileCount"];
	        this.syncedAt = this.convertValues(source["syncedAt"], null);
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
	export class CloudSourceStatus {
	    providerID: string;
	    displayName: string;
	    isAvailable: boolean;
	    isConnected: boolean;
	
	    static createFrom(source: any = {}) {
	        return new CloudSourceStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.providerID = source["providerID"];
	        this.displayName = source["displayName"];
	        this.isAvailable = source["isAvailable"];
	        this.isConnected = source["isConnected"];
	    }
	}

}

export namespace device {
	
	export class DependencyStatus {
	    usbmuxdRunning: boolean;
	    gvfsAvailable: boolean;
	    gphoto2Path: string;
	    ideviceInfoPath: string;
	    distroID: string;
	    distroFamily: string;
	    distroName: string;
	    installCommand: string;
	    missingPackages: string[];
	
	    static createFrom(source: any = {}) {
	        return new DependencyStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.usbmuxdRunning = source["usbmuxdRunning"];
	        this.gvfsAvailable = source["gvfsAvailable"];
	        this.gphoto2Path = source["gphoto2Path"];
	        this.ideviceInfoPath = source["ideviceInfoPath"];
	        this.distroID = source["distroID"];
	        this.distroFamily = source["distroFamily"];
	        this.distroName = source["distroName"];
	        this.installCommand = source["installCommand"];
	        this.missingPackages = source["missingPackages"];
	    }
	}
	export class Device {
	    name: string;
	    vendorID: string;
	    productID: string;
	    serial: string;
	    type: string;
	    mountPath: string;
	    // Go type: time
	    detectedAt: any;
	
	    static createFrom(source: any = {}) {
	        return new Device(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.vendorID = source["vendorID"];
	        this.productID = source["productID"];
	        this.serial = source["serial"];
	        this.type = source["type"];
	        this.mountPath = source["mountPath"];
	        this.detectedAt = this.convertValues(source["detectedAt"], null);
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

export namespace exporting {
	
	export class Place {
	    destination: string;
	    folderExists: boolean;
	    missing: boolean;
	    freeBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new Place(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.destination = source["destination"];
	        this.folderExists = source["folderExists"];
	        this.missing = source["missing"];
	        this.freeBytes = source["freeBytes"];
	    }
	}

}

export namespace jobs {
	
	export class Job {
	    id: number;
	    kind: string;
	    dir: string;
	    done: number;
	    total: number;
	    unit: string;
	    step: string;
	    state: string;
	    message: string;
	    canStop: boolean;
	    canPause: boolean;
	    started: number;
	    ended: number;
	    destination?: string;
	    destinationNearby?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Job(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.kind = source["kind"];
	        this.dir = source["dir"];
	        this.done = source["done"];
	        this.total = source["total"];
	        this.unit = source["unit"];
	        this.step = source["step"];
	        this.state = source["state"];
	        this.message = source["message"];
	        this.canStop = source["canStop"];
	        this.canPause = source["canPause"];
	        this.started = source["started"];
	        this.ended = source["ended"];
	        this.destination = source["destination"];
	        this.destinationNearby = source["destinationNearby"];
	    }
	}

}

export namespace model {
	
	export class ExportCount {
	    files: number;
	    bytes: number;
	
	    static createFrom(source: any = {}) {
	        return new ExportCount(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = source["files"];
	        this.bytes = source["bytes"];
	    }
	}
	export class ExportContents {
	    picked: ExportCount;
	    sidecars: ExportCount;
	    liveVideos: ExportCount;
	    raws: ExportCount;
	
	    static createFrom(source: any = {}) {
	        return new ExportContents(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.picked = this.convertValues(source["picked"], ExportCount);
	        this.sidecars = this.convertValues(source["sidecars"], ExportCount);
	        this.liveVideos = this.convertValues(source["liveVideos"], ExportCount);
	        this.raws = this.convertValues(source["raws"], ExportCount);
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
	
	export class ExportFailure {
	    path: string;
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new ExportFailure(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.reason = source["reason"];
	    }
	}
	export class ExportOptions {
	    sidecars: boolean;
	    liveVideo: boolean;
	    raw: boolean;
	    datePrefix: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ExportOptions(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sidecars = source["sidecars"];
	        this.liveVideo = source["liveVideo"];
	        this.raw = source["raw"];
	        this.datePrefix = source["datePrefix"];
	    }
	}
	export class ExportResult {
	    exported: string[];
	    failures: ExportFailure[];
	    contents: ExportContents;
	    stopped: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ExportResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.exported = source["exported"];
	        this.failures = this.convertValues(source["failures"], ExportFailure);
	        this.contents = this.convertValues(source["contents"], ExportContents);
	        this.stopped = source["stopped"];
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
	export class Photo {
	    Path: string;
	    ThumbnailPath: string;
	    Width: number;
	    Height: number;
	    Size: number;
	    // Go type: time
	    TakenAt: any;
	    IsVideo: boolean;
	    Duration: number;
	    TrimStart: number;
	    TrimEnd: number;
	    isRAW: boolean;
	    rawFormat: string;
	    companionPath: string;
	    isRAWCompanion: boolean;
	
	    static createFrom(source: any = {}) {
	        return new Photo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Path = source["Path"];
	        this.ThumbnailPath = source["ThumbnailPath"];
	        this.Width = source["Width"];
	        this.Height = source["Height"];
	        this.Size = source["Size"];
	        this.TakenAt = this.convertValues(source["TakenAt"], null);
	        this.IsVideo = source["IsVideo"];
	        this.Duration = source["Duration"];
	        this.TrimStart = source["TrimStart"];
	        this.TrimEnd = source["TrimEnd"];
	        this.isRAW = source["isRAW"];
	        this.rawFormat = source["rawFormat"];
	        this.companionPath = source["companionPath"];
	        this.isRAWCompanion = source["isRAWCompanion"];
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

export namespace moves {
	
	export class DedupStatus {
	    hasDuplicates: boolean;
	    duplicateCount: number;
	    duplicates: model.Photo[];
	    undoCount: number;
	
	    static createFrom(source: any = {}) {
	        return new DedupStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.hasDuplicates = source["hasDuplicates"];
	        this.duplicateCount = source["duplicateCount"];
	        this.duplicates = this.convertValues(source["duplicates"], model.Photo);
	        this.undoCount = source["undoCount"];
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
	export class DuplicateShot {
	    files: model.Photo[];
	    sidecars: string[];
	    reason: string;
	
	    static createFrom(source: any = {}) {
	        return new DuplicateShot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = this.convertValues(source["files"], model.Photo);
	        this.sidecars = source["sidecars"];
	        this.reason = source["reason"];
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
	export class DuplicateGroup {
	    keep: DuplicateShot;
	    duplicates: DuplicateShot[];
	
	    static createFrom(source: any = {}) {
	        return new DuplicateGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.keep = this.convertValues(source["keep"], DuplicateShot);
	        this.duplicates = this.convertValues(source["duplicates"], DuplicateShot);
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
	export class DedupeResult {
	    uniquePhotos: model.Photo[];
	    duplicateGroups: DuplicateGroup[];
	    notCompared: number;
	
	    static createFrom(source: any = {}) {
	        return new DedupeResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.uniquePhotos = this.convertValues(source["uniquePhotos"], model.Photo);
	        this.duplicateGroups = this.convertValues(source["duplicateGroups"], DuplicateGroup);
	        this.notCompared = source["notCompared"];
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
	
	
	export class MovedDuplicate {
	    originalPath: string;
	    movedPath: string;
	
	    static createFrom(source: any = {}) {
	        return new MovedDuplicate(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.originalPath = source["originalPath"];
	        this.movedPath = source["movedPath"];
	    }
	}
	export class MoveDuplicatesResult {
	    moved: MovedDuplicate[];
	    errors: string[];
	    cancelled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MoveDuplicatesResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.moved = this.convertValues(source["moved"], MovedDuplicate);
	        this.errors = source["errors"];
	        this.cancelled = source["cancelled"];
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
	export class MoveRejectsResult {
	    moved: MovedDuplicate[];
	    skipped: string[];
	    errors: string[];
	    cancelled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new MoveRejectsResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.moved = this.convertValues(source["moved"], MovedDuplicate);
	        this.skipped = source["skipped"];
	        this.errors = source["errors"];
	        this.cancelled = source["cancelled"];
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
	
	export class RejectShot {
	    photo: string;
	    files: string[];
	
	    static createFrom(source: any = {}) {
	        return new RejectShot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.photo = source["photo"];
	        this.files = source["files"];
	    }
	}
	export class RejectPlan {
	    id: string;
	    shots: RejectShot[];
	    files: number;
	    bytes: number;
	    partnersStay: number;
	    notFound: string[];
	    undoCount: number;
	
	    static createFrom(source: any = {}) {
	        return new RejectPlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.shots = this.convertValues(source["shots"], RejectShot);
	        this.files = source["files"];
	        this.bytes = source["bytes"];
	        this.partnersStay = source["partnersStay"];
	        this.notFound = source["notFound"];
	        this.undoCount = source["undoCount"];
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
	
	export class SimilarShot {
	    files: model.Photo[];
	    sidecars: string[];
	    reason: string;
	    keep: boolean;
	
	    static createFrom(source: any = {}) {
	        return new SimilarShot(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.files = this.convertValues(source["files"], model.Photo);
	        this.sidecars = source["sidecars"];
	        this.reason = source["reason"];
	        this.keep = source["keep"];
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
	export class SimilarGroup {
	    shots: SimilarShot[];
	
	    static createFrom(source: any = {}) {
	        return new SimilarGroup(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.shots = this.convertValues(source["shots"], SimilarShot);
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
	
	export class UndoDuplicatesResult {
	    restored: number;
	    renamed: string[];
	    missing: string[];
	    errors: string[];
	    cancelled: boolean;
	
	    static createFrom(source: any = {}) {
	        return new UndoDuplicatesResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.restored = source["restored"];
	        this.renamed = source["renamed"];
	        this.missing = source["missing"];
	        this.errors = source["errors"];
	        this.cancelled = source["cancelled"];
	    }
	}

}

export namespace ratings {
	
	export class RatingFiles {
	    saved: number;
	    waiting: number;
	    failed: number;
	    toDecide: number;
	    unsaved: number;
	    photos: Record<string, string>;
	    announce: boolean;
	
	    static createFrom(source: any = {}) {
	        return new RatingFiles(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.saved = source["saved"];
	        this.waiting = source["waiting"];
	        this.failed = source["failed"];
	        this.toDecide = source["toDecide"];
	        this.unsaved = source["unsaved"];
	        this.photos = source["photos"];
	        this.announce = source["announce"];
	    }
	}

}

export namespace review {
	
	export class Row {
	    path: string;
	    setFlag: boolean;
	    flagTo: string;
	    setStars: boolean;
	    starsTo: number;
	    flag: string;
	    stars: number;
	    reason: string;
	    choice: string;
	    state: string;
	    status: string;
	
	    static createFrom(source: any = {}) {
	        return new Row(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.setFlag = source["setFlag"];
	        this.flagTo = source["flagTo"];
	        this.setStars = source["setStars"];
	        this.starsTo = source["starsTo"];
	        this.flag = source["flag"];
	        this.stars = source["stars"];
	        this.reason = source["reason"];
	        this.choice = source["choice"];
	        this.state = source["state"];
	        this.status = source["status"];
	    }
	}
	export class Proposal {
	    run: number;
	    folder: string;
	    by: string;
	    rows: Row[];
	
	    static createFrom(source: any = {}) {
	        return new Proposal(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.run = source["run"];
	        this.folder = source["folder"];
	        this.by = source["by"];
	        this.rows = this.convertValues(source["rows"], Row);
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

export namespace scoring {
	
	export class ModelSpec {
	    Name: string;
	    Filename: string;
	    URL: string;
	    SHA256: string;
	    Size: number;
	
	    static createFrom(source: any = {}) {
	        return new ModelSpec(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.Name = source["Name"];
	        this.Filename = source["Filename"];
	        this.URL = source["URL"];
	        this.SHA256 = source["SHA256"];
	        this.Size = source["Size"];
	    }
	}
	export class PluginStatus {
	    name: string;
	    category: string;
	    available: boolean;
	    models: ModelSpec[];
	
	    static createFrom(source: any = {}) {
	        return new PluginStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.category = source["category"];
	        this.available = source["available"];
	        this.models = this.convertValues(source["models"], ModelSpec);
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

export namespace storage {
	
	export class AIScore {
	    photoPath: string;
	    overallScore: number;
	    faceCount: number;
	    provider: string;
	    // Go type: time
	    scoredAt: any;
	    aestheticScore: number;
	    sharpnessScore: number;
	    bestFaceSharpness: number;
	    compositionScore: number;
	
	    static createFrom(source: any = {}) {
	        return new AIScore(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.photoPath = source["photoPath"];
	        this.overallScore = source["overallScore"];
	        this.faceCount = source["faceCount"];
	        this.provider = source["provider"];
	        this.scoredAt = this.convertValues(source["scoredAt"], null);
	        this.aestheticScore = source["aestheticScore"];
	        this.sharpnessScore = source["sharpnessScore"];
	        this.bestFaceSharpness = source["bestFaceSharpness"];
	        this.compositionScore = source["compositionScore"];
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
	export class AgentAction {
	    at: number;
	    action: string;
	    decision: string;
	    photos: number;
	    result: string;
	
	    static createFrom(source: any = {}) {
	        return new AgentAction(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.at = source["at"];
	        this.action = source["action"];
	        this.decision = source["decision"];
	        this.photos = source["photos"];
	        this.result = source["result"];
	    }
	}
	export class FaceCluster {
	    id: number;
	    folderPath: string;
	    label: string;
	    representativePath: string;
	    photoCount: number;
	    hidden: boolean;
	    photoPaths: string[];
	
	    static createFrom(source: any = {}) {
	        return new FaceCluster(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.folderPath = source["folderPath"];
	        this.label = source["label"];
	        this.representativePath = source["representativePath"];
	        this.photoCount = source["photoCount"];
	        this.hidden = source["hidden"];
	        this.photoPaths = source["photoPaths"];
	    }
	}
	export class FaceDetection {
	    id: number;
	    photoPath: string;
	    clusterId?: number;
	    bboxX: number;
	    bboxY: number;
	    bboxW: number;
	    bboxH: number;
	    eyeSharpness: number;
	    expression: number;
	    eyeBlink: number;
	    confidence: number;
	    embedding?: number[];
	
	    static createFrom(source: any = {}) {
	        return new FaceDetection(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.photoPath = source["photoPath"];
	        this.clusterId = source["clusterId"];
	        this.bboxX = source["bboxX"];
	        this.bboxY = source["bboxY"];
	        this.bboxW = source["bboxW"];
	        this.bboxH = source["bboxH"];
	        this.eyeSharpness = source["eyeSharpness"];
	        this.expression = source["expression"];
	        this.eyeBlink = source["eyeBlink"];
	        this.confidence = source["confidence"];
	        this.embedding = source["embedding"];
	    }
	}
	export class MarkChange {
	    path: string;
	    setFlag: boolean;
	    flagFrom: string;
	    flagTo: string;
	    setStars: boolean;
	    starsFrom: number;
	    starsTo: number;
	    proposal?: number;
	
	    static createFrom(source: any = {}) {
	        return new MarkChange(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.setFlag = source["setFlag"];
	        this.flagFrom = source["flagFrom"];
	        this.flagTo = source["flagTo"];
	        this.setStars = source["setStars"];
	        this.starsFrom = source["starsFrom"];
	        this.starsTo = source["starsTo"];
	        this.proposal = source["proposal"];
	    }
	}
	export class VLMRankingRow {
	    photoPath: string;
	    rank: number;
	    relativeScore: number;
	    notes: string;
	    tokensUsed: number;
	
	    static createFrom(source: any = {}) {
	        return new VLMRankingRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.photoPath = source["photoPath"];
	        this.rank = source["rank"];
	        this.relativeScore = source["relativeScore"];
	        this.notes = source["notes"];
	        this.tokensUsed = source["tokensUsed"];
	    }
	}
	export class VLMRankingGroupRow {
	    folderPath: string;
	    groupLabel: string;
	    photoCount: number;
	    explanation: string;
	    modelName: string;
	    promptVersion: number;
	    customInstructionsHash: string;
	    rankings: VLMRankingRow[];
	
	    static createFrom(source: any = {}) {
	        return new VLMRankingGroupRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.folderPath = source["folderPath"];
	        this.groupLabel = source["groupLabel"];
	        this.photoCount = source["photoCount"];
	        this.explanation = source["explanation"];
	        this.modelName = source["modelName"];
	        this.promptVersion = source["promptVersion"];
	        this.customInstructionsHash = source["customInstructionsHash"];
	        this.rankings = this.convertValues(source["rankings"], VLMRankingRow);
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

export namespace suggest {
	
	export class Change {
	    path: string;
	    setFlag: boolean;
	    flagFrom: string;
	    flagTo: string;
	    setStars: boolean;
	    starsFrom: number;
	    starsTo: number;
	
	    static createFrom(source: any = {}) {
	        return new Change(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.path = source["path"];
	        this.setFlag = source["setFlag"];
	        this.flagFrom = source["flagFrom"];
	        this.flagTo = source["flagTo"];
	        this.setStars = source["setStars"];
	        this.starsFrom = source["starsFrom"];
	        this.starsTo = source["starsTo"];
	    }
	}

}

