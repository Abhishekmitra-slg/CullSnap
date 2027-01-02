import type { Page } from '../page.ts';

export const ai: readonly Page[] = [
    {
        id: 'ai',
        group: 'AI',
        title: 'AI analysis',
        summary: 'Scores, faces and sharpness, worked out on your computer.',
        words: 'artificial intelligence score analyze best eyes closed blink sharp local offline private model machine learning',
        onSystem: {
            windows: 'On Windows the analysis needs the Visual C++ Redistributable from Microsoft. If it is missing, CullSnap says so.',
        },
        text: `
The analysis gives each photo a score, finds faces and groups them by person. The photos stay on this computer. Photos are sent out only if you add an AI provider yourself, see [page:providers].

## The first time
1. Turn on [setting:aiScoringEnabled].
2. Under [setting:aiModels], press **Download models**. That is about 270 MB, once. If some models are there already, only the rest is downloaded, and Settings shows how much that is.
3. Open a folder and press **Analyze with AI** in the sidebar.

You can keep culling while it runs. At the end, **Activity** says what this run did: the photos it analyzed, not those done earlier. See [page:activity].

## Use the results
- The inspector shows the score and its reasons under **AI opinion**, with who made them and on which day: CullSnap’s models, or the provider and model that wrote the description. Where both had a part, what each did is listed under its own name. Where descriptions in a folder come from more than one model on this computer, it also says which one described the photo.
- Sort by **AI score**, or show only the best with the filter **More**.
- **AI on this photo**, below the opinion, lists what was done to the photo and who did it: CullSnap’s models or a provider, and when. Results that were deleted are listed too. Press **Show earlier** for older ones. Results made before CullSnap kept this record are not in it.
- **Earlier AI work**, at the end of **Activity**, lists each time AI worked: what it did (**Scoring**, **Describing**, **Comparing**), who did it, on how many photos, what it cost where that is known, and when. A run that you paused and continued has one count for both parts, shown with the later one. Press **Show these photos** to see only those of the open folder. While they are shown, the filter bar has **One AI run**; press it to see everything again.
- **Eyes may be closed** is a hint, and it can be wrong: laughing or looking down can look like closed eyes. It never changes a score.

The AI only gives an opinion. It never picks, rejects or moves a photo.

## The AI pages of the settings
Under AI the settings show one line each for **AI analysis**, **AI providers** and **Use and cost**, saying how things stand. Press a line to open that page.

## What counts in the score
Sharpness is measured wherever CullSnap’s models work; a photo that only a provider described has none, see [page:describe]. Faces count only where there are some. Look and composition count only for photos that have a description, see [page:describe]. Under [setting:aiWeights] you say how much each part counts. The scores change at once, without a new analysis.

**Re-analyze from scratch** makes all results of the folder again. To delete the descriptions and rankings of all folders, or the model that makes them, use [setting:aiData]. Scores, faces and people stay.

## Save the record
**Save the record of AI use…**, under [setting:aiRecord], writes a CSV file with the record of what was done to which photo, by what and when, your own marks among it. Times are in UTC. It holds the names of folders, files and people, so share it with care.

**Clear the record…** deletes that record after asking, for all folders. Your photos, marks, scores, descriptions and the count of use and cost stay. Runs of a provider or an assistant that count towards use stay listed under **Earlier AI work** in **Activity**, without their folder or photos, and suggestions that still wait for your answer stay too. **AI on this photo** then starts anew.
`,
        settings: ['aiOverview', 'aiScoringEnabled', 'aiModels', 'aiWeights', 'aiData'],
        methods: [
            'SetAIScoringEnabled', 'GetAIScoringStatus', 'DownloadAIModels', 'RunAIAnalysis', 'CancelAIAnalysis', 'GetAIResults',
            'GetPhotoAIScore', 'GetPhotoHistory', 'GetAIRuns', 'GetRunPhotos', 'ExportAIRecord', 'ClearAIRecord', 'GetAIWeights', 'SetAIWeights', 'ClearAIData', 'ClearVLMData', 'ClearAllVLMData',
        ],
        sources: [
            'components/ReanalyzeModal.tsx', 'hooks/useAIRun.ts', 'components/AnalysisCounts.tsx', 'inspector/InfoTab.tsx', 'inspector/reason.ts', 'inspector/AIHistory.tsx', 'inspector/history.ts', 'shell/PastRuns.tsx', 'people/FacesTab.tsx', 'filters/FilterBar.tsx',
            'settings/ai.tsx', 'settings/AIOverview.tsx',
        ],
    },
    {
        id: 'people',
        group: 'AI',
        title: 'People',
        summary: 'Find all photos of one person, and the best of them.',
        words: 'faces names group rename merge hide recognise portrait private',
        text: `
People appear after an analysis, see [page:ai]. Faces are compared on this computer.

1. Press **People** at the top of the window.
2. Click a face to see only the photos of that person.
3. Click the name to change it.

## Put them in order
Click the three dots beside a person, or right-click the face:

- **Merge with...** when one person is there twice. This can’t be undone.
- **Hide from filter** for people who don’t matter. They are kept under **Hidden people** and can be shown again.

**Best first** ranks the photos of one person. It is there once the photos have descriptions, see [page:describe].

## Check faces up close
The tab **People** of the inspector shows each face of the current photo at 100%. Click one to jump there in the large photo.

Names stay when you analyze the folder again, unless you choose to forget the people.
`,
        methods: [
            'RenameFaceCluster', 'MergeFaceClusters', 'HideFaceCluster', 'GetPersonPicture', 'GetFaceCrops', 'GetVLMRankingsForFolder',
        ],
        sources: ['people/'],
    },
    {
        id: 'describe',
        group: 'AI',
        title: 'Descriptions',
        summary: 'Let a model on your computer say what is good about a photo.',
        words: 'gemma vlm caption aesthetic composition explain engine memory instructions prompt tokens llama mlx',
        onSystem: {
            windows: 'The model that describes photos on this computer does not run on Windows. An AI provider can describe them instead.',
        },
        text: `
A description says in words how a photo is composed and lit, and adds these two to its score. It is optional, and needs the AI analysis to be on.

1. Under [setting:aiEngine], press **Download a description model**.
2. Choose a model. CullSnap recommends one that fits this computer. The download is 4 to 6 GB.
3. Press **Analyze with AI**. Descriptions are made after the scores and take much longer.

The photos stay on this computer.

## Tell it what you like
Write it under [setting:aiInstructions], for example that you prefer natural light. The model on this computer and an AI provider both get it. Under the box you see how much it adds to every photo. **Show the full prompt** shows all the text that goes with a photo, to read and copy.

This changes new descriptions only. The inspector says when older ones are out of date. The model on this computer reads only the start of a very long text, and CullSnap says how much.

## Memory
The model needs several gigabytes of memory while it works. With [setting:keepAIEngineRunning] it stays there, so that the next analysis starts faster.
`,
        settings: ['aiEngine', 'keepAIEngineRunning', 'aiInstructions'],
        methods: [
            'GetVLMStatus', 'GetVLMDetailedStatus', 'GetStaleVLMStatus', 'DownloadVLMModel', 'DeleteVLMModel', 'StartVLMEngine', 'StopVLMEngine',
            'GetVLMCustomInstructions', 'SetVLMCustomInstructions', 'CheckInstructions', 'GetPromptPreview',
        ],
        sources: [
            'components/AIOnboardingModal.tsx', 'components/SystemStatus.tsx', 'settings/ai.tsx', 'settings/Instructions.tsx',
            'cloudai/PromptDialog.tsx',
        ],
    },
    {
        id: 'connected-programs',
        group: 'AI',
        title: 'Connected programs',
        summary: 'Let your own programs and scripts work on CullSnap, and choose what each may do.',
        words: 'claude code codex gemini copilot cursor vscode terminal command line cullsnap script automate',
        text: `
A program that you run yourself, such as Claude Code or a script, can use CullSnap from outside. This differs from an assistant inside CullSnap: CullSnap can't see what else such a program does, or where it sends your photos.

Not every version of CullSnap offers this. Where it does, the settings have it under AI, at [setting:connectedPrograms].

## Add a program
1. Press **Add a program…**, choose the program, name it and read what it will see. Press **Add**.
2. Press **Set up** beside it. Under **Connect** is what to give the program: a command to run once, or text for its settings. Press **Copy**.
3. Start a new session in the program.

## What it may see and do
Under **Set up**, each kind of step has its own row. A new program can see the lists, photos and faces of the folder that CullSnap shows, and suggests marks that you review. Steps that change something ask you each time. **Off** refuses them. Only marks can be set to **Marks by itself**.

## Folders
A new program works on the folder that CullSnap shows. Press **Every folder I open** or **Choose folders…** to change that. **Only the folder shown** goes back.

## Stop it
**Pause** ends what the program is doing and refuses it until you press **Resume**. **Remove…** forgets it.

## The command
Under **The** cullsnap **command**, press **Install the command** to use cullsnap in a terminal and in scripts. If it says that your terminal does not look there, add the folder to your PATH. **Repair** points it at CullSnap again after CullSnap has moved. **Remove the command** takes it away.
`,
        settings: ['connectedPrograms'],
        methods: ['GetConnections', 'GetConnectionConsent', 'AddConnection', 'PauseConnection', 'ResumeConnection', 'RemoveConnection',
            'SetConnectionFolders', 'ChooseConnectionFolder', 'SetConnectionPermission', 'GetConnectionEntry',
            'GetCommandInstall', 'InstallCommand', 'RemoveCommand'],
        sources: ['connect/'],
    },
    {
        id: 'providers',
        group: 'AI',
        title: 'Use an AI provider',
        summary: 'Let a company such as OpenAI describe your photos, with your own key.',
        words: 'openai chatgpt gemini google openrouter mistral groq api key cloud cost budget privacy consent agreement ollama lm studio custom endpoint local server network',
        text: `
This is optional. Small copies of your photos go to the company you choose, and it bills you. Scores and faces are still worked out on this computer.

1. Under [setting:aiProviders], press **Add a provider…**.
2. Choose the provider and paste your key. **Get a key** opens its page. Then press **Save key**. Where no key is needed, press **Continue without a key**.
3. Choose a model and, for a company, a budget for a month.
4. Press **Test connection**. It sends a drawing and none of your photos.
5. Read what would be sent, and agree if that is fine with you.
6. Under [setting:aiDescribeWith], choose the provider. **Providers and keys** there leads back to the providers.

## Ollama, LM Studio and your own server
Ollama and LM Studio run a model on your computer. Start the program and load a model that can look at pictures, then add it with its own entry if the list offers one, or with Custom and its address: http://localhost:11434/v1 for Ollama, http://localhost:1234/v1 for LM Studio. It needs no key, costs nothing and has no budget. The same goes for a program that passes your requests on to a service that bills you: CullSnap counts it as free and sets no limit on it, so set one at that service. To use one on another computer, type its address. An address in your network without encryption needs your go-ahead in the same sheet, and then your photos cross the network unprotected. Ollama’s cloud models run on ollama.com, so CullSnap refuses them. With LM Link switched on, LM Studio can run a request on another of your devices. A program like these can be several times slower than CullSnap’s own model.

## What is sent
A small copy of each photo you confirm, and your instructions. **Show the text that is sent** in the question about sending shows the words. Not sent are the original file, its name, the date, the place, camera data and names of people. Faces can be recognised in the copy, so think of the people in it, and of your clients.

## Money
CullSnap stops at your budget. It counts for itself and can be a little off, so also set a limit at the provider. Anthropic bills a tenth more for an account set to process in the US, and CullSnap counts that higher price unless the answer says otherwise. See [page:usage] for what you have used.

Your key is stored in the keychain of your system. **Withdraw agreement** stops any sending. **Remove provider…** also deletes the key. While AI analysis is off, the page of providers only offers to withdraw an agreement.

How to start a run: [page:paid].
`,
        settings: ['aiDescribeWith', 'aiProviders'],
        methods: [
            'GetAIProviders', 'SaveAIProvider', 'SaveAIProviderKey', 'ListAIModels', 'TestAIProvider', 'CancelAITest', 'GetAIConsent',
            'AgreeToAIProvider', 'WithdrawAIConsent', 'UseAIProvider', 'RemoveAIProvider',
        ],
        sources: ['aiWords.ts', 'cloudai/ConsentSheet.tsx', 'cloudai/DescribeWith.tsx', 'cloudai/ProviderSheet.tsx', 'cloudai/format.ts'],
    },
    {
        id: 'paid',
        group: 'AI',
        title: 'A run with an AI provider',
        summary: 'See the cost before anything is sent, and stay below a limit.',
        words: 'price estimate dollars tokens limit budget spend send photos openai gemini',
        text: `
First set up a provider, see [page:providers].

1. Press **Analyze with AI** in the sidebar. CullSnap shows how many photos it would send and about what that costs. Nothing has been sent yet.
2. Choose which photos: all without a description, only the picked ones of these, or all again. With photos selected or filtered, you can also send only those of them. If you stop while all are described again, the photos not done yet keep their old description and count as without one, so you can finish without paying for the others twice.
3. Change the limit of this run if you want to.
4. Press the button that sends them. With **Cancel** nothing is sent.

To save money, cull first and send only the picked photos. Rejected photos and videos are never sent.

The sheet also says when the face and sharpness models aren't ready, and how many photos are left out because they were changed since those models measured them.

**Skip descriptions and score on this computer only** runs the analysis without the provider.

## Without the face and sharpness models
A provider can describe photos even where the [setting:aiModels] aren't downloaded or can't work. The photos then get a description and a score from it, but no sharpness, faces or people. Once the models work, **Analyze with AI** adds those and keeps the descriptions. If you chose to forget the people when analyzing from scratch, they are forgotten all the same.

## Pause
**Pause** under **Activity** sends nothing new and waits up to half a minute for what is already on its way, so that it counts at its real price. **Stop** cuts off at once.

## When a limit is reached
The run stops. The photos it finished keep their descriptions. Press **Continue** under **Activity**, or start again with a higher limit.
`,
        methods: ['EstimateCloudRun', 'StartCloudRun', 'PausedCloudRun', 'ContinueCloudRun'],
        sources: ['cloudai/RunSheet.tsx', 'cloudai/estimate.ts', 'shell/Activity.tsx'],
    },
    {
        id: 'usage',
        group: 'AI',
        title: 'What AI has used',
        summary: 'Tokens, costs and budgets, at the bottom of the window.',
        words: 'tokens cost money spend price budget usage month bill statistics',
        text: `
**AI this month** at the bottom of the window shows the tokens used since the first of the month. With an AI provider it also shows the cost, if CullSnap knows the price of the model. Click it for each source, its budget, and the run that is going on or was the last.

A token is a small piece of text or picture. Models count their work in tokens, and providers bill by them. What your own computer does costs nothing, and so does a program of your own in your network.

A request that a stop or a pause cut off may still be billed. Once its run is over, CullSnap counts it at the most it could have cost, so a total can be more than the tokens sent and received. While a run that you continued is going on, what the pause cut off is left out until the run ends.

## Near the limit
CullSnap tells you when 80% of a budget is used, and when it is used up. Then no more photos go to that provider this month, unless you raise the budget, see [page:providers].

## Every month and run
The page Use and cost of the settings lists under [setting:aiTokens] each month by source, and each run of a provider with its descriptions, tokens and cost. **price unknown** means that CullSnap has no price for that model, so look at the bill of the provider.

The costs are CullSnap's own count. The bill of the provider is what counts.
`,
        settings: ['aiTokens', 'aiRecord'],
        methods: ['GetAIUsage'],
        sources: ['usage/', 'settings/ai.tsx'],
    },
];
