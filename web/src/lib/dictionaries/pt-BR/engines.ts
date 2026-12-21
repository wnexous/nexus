// pages/engines.tsx
export default {
  'Engine deleted': 'Motor apagado',
  Engines: 'Motores',
  'New engine': 'Novo motor',
  Name: 'Nome',
  Model: 'Modelo',
  Agents: 'Agentes',
  'own instructions': 'instruções próprias',
  'on {provider}': 'em {provider}',
  Edit: 'Editar',
  Delete: 'Apagar',
  'To delete it, change the engine of these agents first': 'Pra apagar, troca o motor desses agentes antes',
  'Delete the engine {name}?': 'Apagar o motor {name}?',
  'No engines yet. An engine runs on a provider: create a provider first.':
    'Nenhum motor ainda. Um motor roda num provider: cria um provider primeiro.',
  'No engines yet. An engine is what makes an agent think: a model from a provider.':
    'Nenhum motor ainda. Um motor é o que faz o agente pensar: um modelo de um provider.',
  'Engine saved': 'Motor salvo',

  'What it is': 'O que é',
  'What makes the agent think: the loop that reads what comes in, calls the model and runs the tools. The agent is who it is (name, rules, memory, skills); the engine is the heart; the environment is where it works. Each agent is tied to one engine, and an engine serves as many agents as you want.':
    'O que faz o agente pensar: o laço que lê o que chega, chama o modelo e roda as ferramentas. O agente é quem ele é (nome, regras, memória, skills); o motor é o coração; o ambiente é onde ele trabalha. Cada agente está ligado a um motor, e um motor serve quantos agentes você quiser.',
  'Why separate': 'Por que separado',
  "Changing an engine's model, provider or effort changes it at once for every agent tied to it. And switching an agent's engine doesn't touch who it is: the memory, the rules and the conversation carry on.":
    'Mudar o modelo, o provider ou o esforço de um motor muda de uma vez pra todos os agentes ligados nele. E trocar o motor de um agente não mexe em quem ele é: a memória, as regras e a conversa continuam.',
  Kinds: 'Tipos',
  "Nexus is Nexus's own loop: it runs on token providers (except OpenAI's), and never on a subscription. Claude Agent SDK is Claude Code running as an engine: it runs on your Claude subscription or an Anthropic token, and only with Claude models, because that is what Anthropic supports. Codex is OpenAI's agent running as an engine: it runs on an OpenAI API key or your ChatGPT subscription, with the models Codex lists. OpenCode is an open agent running as an engine: it runs on key providers, except OpenAI's. Antigravity is Google's agent (agy) running as an engine: it runs only on your Gemini subscription, with the models the plan offers. Each kind says which providers it runs on, and the page only shows the ones that fit; the API refuses the rest.":
    'Nexus é o laço do próprio Nexus: roda nos providers de token (menos o da OpenAI), e nunca numa assinatura. Claude Agent SDK é o Claude Code rodando como motor: roda na sua assinatura do Claude ou num token da Anthropic, e só com modelos Claude, porque é o que a Anthropic suporta. Codex é o agente da OpenAI rodando como motor: roda numa chave de API da OpenAI ou na sua assinatura ChatGPT, com os modelos que o Codex lista. OpenCode é um agente aberto rodando como motor: roda nos providers de chave, menos o da OpenAI. Antigravity é o agente do Google (agy) rodando como motor: roda só na sua assinatura Gemini, com os modelos que o plano oferece. Cada tipo diz em quais providers roda, e a tela só mostra os que servem; a API recusa o resto.',
  'Claude Agent SDK engine': 'Motor Claude Agent SDK',
  "It runs in a separate container (the motor), with the official SDK. The agent keeps Nexus's tools (events, files, browser, tasks), and the SDK leads the conversation: it keeps and summarizes the conversation by itself, so there is no summary field here. Without an environment, the agent has only Nexus's tools. With an environment, Claude Code runs inside it, in the agent's work folder, with only its tools that work on the machine (terminal, reading, editing and searching files) and web search. The rest is Nexus's: page, memory, plan, tasks, skills. If it tries to open, install or look for a browser of its own on the machine (Playwright, Puppeteer, Chrome), the engine refuses and tells it to use Nexus's browser; running a project's tests with playwright test still works. For this the environment needs Claude Code installed, at the motor's version or newer.":
    'Roda num container à parte (o motor), com o SDK oficial. O agente continua com as ferramentas do Nexus (eventos, arquivos, navegador, tarefas), e quem conduz a conversa é o SDK: ele guarda e resume a conversa sozinho, então aqui não tem o campo de resumo. Sem ambiente, o agente só tem as ferramentas do Nexus. Com ambiente, o Claude Code roda lá dentro, na pasta de trabalho do agente, só com as ferramentas dele que trabalham na máquina (terminal, ler, editar e buscar arquivos) e a busca na web. O resto é do Nexus: página, memória, plano, tarefas, skills. Se ele tentar abrir, instalar ou procurar um navegador próprio na máquina (Playwright, Puppeteer, Chrome), o motor recusa e manda usar o navegador do Nexus; rodar os testes de um projeto com playwright test continua valendo. Pra isso o ambiente precisa ter o Claude Code instalado, na versão do motor ou mais nova.',
  'Claude Agent SDK limits': 'Limites do Claude Agent SDK',
  "The browser lock catches the usual ways, but a script that opens a browser from a file gets through. What the agent does with Claude Code's tools in the environment doesn't go through Nexus's approvals, and Nexus keeps only the first and the last 10,000 characters of each result. The model's reasoning doesn't show in the turn. There is no fs_look (asking about an image or PDF in a separate call): the agent sees images with fs_see. Switching an agent between a Nexus engine and a Claude Agent SDK one starts a new conversation; the files and the memory stay. If Nexus restarts in the middle of a turn, the turn carries on afterwards, but a call that was midway may happen again. The conversation of an agent without an environment is on the motor's disk; that of an agent with an environment is in the environment, in ~/.claude.":
    'A trava do navegador pega os jeitos comuns, mas um script que abre um navegador a partir de um arquivo passa. O que o agente faz com as ferramentas do Claude Code no ambiente não passa pelas aprovações do Nexus, e o Nexus guarda só os primeiros e os últimos 10 mil caracteres de cada resultado. O raciocínio do modelo não aparece no turno. Não tem fs_look (perguntar sobre uma imagem ou PDF numa chamada à parte): o agente vê imagens com fs_see. Trocar um agente entre um motor Nexus e um Claude Agent SDK começa uma conversa nova; os arquivos e a memória ficam. Se o Nexus reiniciar no meio de um turno, o turno continua depois, mas uma chamada que estava no meio pode se repetir. A conversa de um agente sem ambiente fica no disco do motor; a de um agente com ambiente fica no ambiente, em ~/.claude.',
  'Codex engine': 'Motor Codex',
  "It runs in the same separate container (the motor), with OpenAI's official SDK, which runs the codex command. The agent has only Nexus's tools: Codex here has no shell, file editing or web search of its own. So an agent with an environment works there with Nexus's ssh tools, as on the Nexus engine, and Codex itself stays in the motor. Codex keeps and summarizes the conversation.":
    'Roda no mesmo container à parte (o motor), com o SDK oficial da OpenAI, que roda o comando codex. O agente fica só com as ferramentas do Nexus: o Codex aqui não tem shell, edição de arquivo nem busca na web dele. Por isso um agente com ambiente trabalha lá com as ferramentas ssh do Nexus, igual no motor Nexus, e o Codex em si fica no motor. Quem guarda e resume a conversa é o Codex.',
  'Codex limits': 'Limites do Codex',
  "Codex reads what comes in during its work only when it finishes what it is doing. The list of models is that of the Codex version in the motor, not of your account: a model the account can't use fails on the first turn. The tokens of what it did between two messages all go into the last reply of that stretch. The model's reasoning doesn't show in the turn. There is no fs_look. Switching an agent to or from a Codex engine starts a new conversation; the files and the memory stay. The conversation is on the motor's disk, and so is the ChatGPT subscription login.":
    'O Codex só lê o que chega no meio do trabalho quando termina o que está fazendo. A lista de modelos é a da versão do Codex que está no motor, não a da sua conta: um modelo que a conta não pode usar falha no primeiro turno. Os tokens do que ele fez entre duas mensagens entram todos na última fala desse trecho. O raciocínio do modelo não aparece no turno. Não tem fs_look. Trocar um agente de ou pra um motor Codex começa uma conversa nova; os arquivos e a memória ficam. A conversa fica no disco do motor, e o login da assinatura ChatGPT também.',
  'OpenCode engine': 'Motor OpenCode',
  "OpenCode is an open agent, free, running in the same separate container (the motor), with its own official SDK. It runs on key providers: Anthropic and those that speak like OpenAI (DeepSeek, Groq, OpenCode Go, SubQ, Abliteration). OpenCode itself calls the provider, with the key, which stays only in memory during the turn. The agent has only Nexus's tools, and the only instructions the model gets are Nexus's text. With an environment, it works there through Nexus's ssh tools. OpenCode keeps and summarizes the conversation.":
    'O OpenCode é um agente aberto, de graça, rodando no mesmo container à parte (o motor), com o SDK oficial dele. Roda nos providers de chave: Anthropic e os que falam igual à OpenAI (DeepSeek, Groq, OpenCode Go, SubQ, Abliteration). Quem chama o provider é o próprio OpenCode, com a chave, que só fica na memória durante o turno. O agente fica só com as ferramentas do Nexus, e o que o modelo recebe de instrução é só o texto do Nexus. Com ambiente, trabalha lá pelas ferramentas ssh do Nexus. Quem guarda e resume a conversa é o OpenCode.',
  'OpenCode limits': 'Limites do OpenCode',
  "It doesn't run on a subscription or on OpenAI's key. On Anthropic, the model has to be one the OpenCode version in the motor knows. The model's reasoning doesn't show in the turn. There is no fs_look. Switching an agent to or from an OpenCode engine starts a new conversation; the files and the memory stay. The conversation is on the motor's disk. Its SDK is new and changes fast: since the motor always takes the newest version, an update may stop this engine until it is adjusted, without bringing the others down.":
    'Não roda em assinatura nem na chave da OpenAI. Na Anthropic, o modelo tem que ser um que a versão do OpenCode no motor conhece. O raciocínio do modelo não aparece no turno. Não tem fs_look. Trocar um agente de ou pra um motor OpenCode começa uma conversa nova; os arquivos e a memória ficam. A conversa fica no disco do motor. O SDK dele é novo e muda rápido: como o motor pega sempre a versão mais nova, uma atualização pode parar esse motor até ser ajustado, sem derrubar os outros.',
  'Engine instructions': 'Instruções do motor',
  "Each engine can have its own: it is its system prompt, the text it gets before anything else. In Claude Code and Codex, they take the place of the maker's instructions; in OpenCode and Nexus, they come before what Nexus says; in Antigravity, they come after agy's own, which it only lets add to. Empty, each keeps its default. After them always come Nexus's (what the agent can do) and the agent's (rules, SOUL, memory). The suggestion button fills in a start, which you can edit. An instruction is a request: the tools the engine has and the locks are what guarantee. Up to 50,000 characters.":
    'Cada motor pode ter as suas: é o system prompt dele, o texto que ele recebe antes de tudo. No Claude Code e no Codex, elas tomam o lugar das instruções do fabricante; no OpenCode e no Nexus, vêm antes do que o Nexus diz; no Antigravity, vêm depois das do agy, que só deixa acrescentar. Vazio, fica o padrão de cada um. Depois sempre vêm as do Nexus (o que o agente pode fazer) e as do agente (regras, SOUL, memória). O botão de sugestão preenche um começo, que dá pra editar. Instrução é pedido: as ferramentas que o motor tem e as travas é que garantem. Até 50 mil caracteres.',
  Versions: 'Versões',
  "The engines that run in the separate container (Claude Agent SDK, Codex, OpenCode, Antigravity) are always the newest version there was when that container was built. They don't update on their own: only when it is deployed again. The list of kinds, when creating an engine, shows the version of each, or why one of them isn't ready.":
    'Os motores que rodam no container à parte (Claude Agent SDK, Codex, OpenCode, Antigravity) são sempre a versão mais nova que existia quando esse container foi construído. Não atualizam sozinhos: só quando ele é publicado de novo. A lista de tipos, ao criar um motor, mostra a versão de cada um, ou por que um deles não está pronto.',
  'When a change takes effect': 'Quando a mudança vale',
  "On the next turn of each agent of the engine, in the same conversation. A running turn ends as it began. A turn waiting for the provider carries on at once if the engine's provider or model changed. The agent is told when the model changes; the reasoning the old model kept doesn't go to the new one, only what it wrote and did.":
    'No próximo turno de cada agente do motor, na mesma conversa. Um turno rodando termina como começou. Um turno que espera o provider continua na hora se o provider ou o modelo do motor mudou. O agente é avisado quando o modelo muda; o raciocínio que o modelo antigo guardou não vai pro novo, só o que ele escreveu e fez.',
  'Conversation summary': 'Resumo da conversa',
  "Past this many tokens, the agent itself summarizes the conversation and carries on in a new session. 0 uses Nexus's default, 150,000; it goes from 20,000 to 2 million. With more, the agent remembers more and each call costs more, because the whole conversation goes in every call. At the start of a turn, two thirds of the number are already enough.":
    'Passando de tantos tokens, a conversa é resumida pelo próprio agente e segue numa sessão nova. 0 usa o padrão do Nexus, 150 mil; vai de 20 mil a 2 milhões. Com mais, o agente lembra de mais coisa e cada chamada custa mais, porque a conversa inteira vai em toda chamada. No começo de um turno, dois terços do número já bastam.',
  Limits: 'Limites',
  "An engine's slug and kind don't change after it is created. An engine with agents can't be deleted, nor a provider with engines. The conversation summary at this many tokens applies only to the Nexus engine.":
    'O slug e o tipo de um motor não mudam depois de criado. Um motor com agentes não pode ser apagado, nem um provider com motores. O resumo da conversa com tantos tokens vale só pro motor Nexus.',

  "Couldn't list the models ({error}). Type the id.": 'Não consegui listar os modelos ({error}). Escreve o id.',
  '1 model on the provider. Click the field or type to choose.': '1 modelo no provider. Clica no campo ou escreve pra escolher.',
  '{n} models on the provider. Click the field or type to choose.': '{n} modelos no provider. Clica no campo ou escreve pra escolher.',
  'Loading the models...': 'Carregando os modelos...',
  Save: 'Salvar',
  Kind: 'Tipo',
  "This kind isn't ready here: {note}": 'Esse tipo não está pronto aqui: {note}',
  "Doesn't change later. The engine is up: {note}.": 'Não muda depois. O motor está no ar: {note}.',
  "Doesn't change later.": 'Não muda depois.',
  '{name} (not ready here)': '{name} (não está pronto aqui)',
  "Doesn't change later. Lowercase letters, digits, dash and _.": 'Não muda depois. Letras minúsculas, números, traço e _.',
  'Opus, high effort': 'Opus, esforço alto',
  'This engine runs on a key provider (Anthropic, DeepSeek, Groq, OpenCode Go, SubQ, Abliteration). Create one in Providers.':
    'Esse motor roda num provider de chave (Anthropic, DeepSeek, Groq, OpenCode Go, SubQ, Abliteration). Cria um em Providers.',
  'This engine runs on an OpenAI API key or your ChatGPT subscription. Create one in Providers.':
    'Esse motor roda numa chave de API da OpenAI ou na sua assinatura ChatGPT. Cria um em Providers.',
  'This engine runs on a Claude subscription or an Anthropic token. Create one in Providers.':
    'Esse motor roda numa assinatura do Claude ou num token da Anthropic. Cria um em Providers.',
  'No provider fits this kind of engine. Create one in Providers.': 'Nenhum provider serve pra esse tipo de motor. Cria um em Providers.',
  "Only key providers show: this engine doesn't run on a subscription or on OpenAI's key.":
    'Só aparecem os providers de chave: esse motor não roda em assinatura nem na chave da OpenAI.',
  'Only OpenAI keys and your ChatGPT subscription show: that is where this engine runs.':
    'Só aparecem as chaves da OpenAI e a sua assinatura ChatGPT: é onde esse motor roda.',
  'Only your Claude subscription and Anthropic tokens show: that is where this engine runs.':
    'Só aparecem a sua assinatura do Claude e tokens da Anthropic: é onde esse motor roda.',
  'Effort (optional)': 'Effort (opcional)',
  "Empty uses the model's default. Not every model takes it.": 'Vazio usa o padrão do modelo. Nem todo modelo aceita.',
  'Summarize the conversation at this many tokens': 'Resumir a conversa com tantos tokens',
  "0 uses Nexus's default: 150,000. It goes from 20,000 to 2 million.": '0 usa o padrão do Nexus: 150 mil. Vai de 20 mil a 2 milhões.',
  'Engine instructions (optional)': 'Instruções do motor (opcional)',
  "Empty: the maker's own instructions.": 'Vazio: as instruções do próprio fabricante.',
  'Replace what is written with the suggestion?': 'Trocar o que está escrito pela sugestão?',
  'Use the suggestion': 'Usar a sugestão',
  Clear: 'Limpar',

  "It is Claude Code's system prompt. Empty: Claude Code's own instructions, with Nexus's after them. With text: it replaces Claude Code's, and Nexus's and the agent's come after. Takes effect from the next call to the model.":
    'É o system prompt do Claude Code. Vazio: as instruções do próprio Claude Code, com as do Nexus depois. Com texto: ele substitui as do Claude Code, e as do Nexus e do agente vêm depois. Vale a partir da próxima chamada ao modelo.',
  "They are Codex's base instructions. Empty: Codex's own, with Nexus's alongside. With text: they replace Codex's, and Nexus's and the agent's stay. Takes effect from the next turn.":
    'São as instruções base do Codex. Vazio: as do próprio Codex, com as do Nexus junto. Com texto: elas substituem as do Codex, e as do Nexus e do agente continuam. Vale a partir do próximo turno.',
  "They come before everything Nexus says. OpenCode here no longer uses its own instructions: empty, the model gets only Nexus's and the agent's. Takes effect from the next turn.":
    'Vêm antes de tudo que o Nexus diz. O OpenCode aqui já não usa as instruções dele: vazio, o modelo recebe só as do Nexus e do agente. Vale a partir do próximo turno.',
  "They come before everything Nexus says (the preamble, the rules and the agent's files). Empty: only Nexus's. Takes effect from the next call to the model.":
    'Vêm antes de tudo que o Nexus diz (o preâmbulo, as regras e os arquivos do agente). Vazio: só o do Nexus. Vale a partir da próxima chamada ao modelo.',
  'None: its agents wait': 'Nenhum: os agentes dele esperam',
  'without a provider: its agents wait': 'sem provider: os agentes dele esperam',
  "Antigravity engine":
    "Motor Antigravity",
  "It runs in the same separate container (the motor), with Google's Antigravity CLI (agy), unchanged, spoken to by ACP, the open protocol it offers to other programs. It runs only on a Gemini subscription provider, signed in with Google. The agent has only Nexus's tools: agy's own (shell, files, web) are denied in its settings, so an agent with an environment works there with Nexus's ssh tools, and agy itself stays in the motor. agy keeps the conversation.":
    "Roda no mesmo container à parte (o motor), com o Antigravity CLI do Google (agy), sem mudança, conversando por ACP, o protocolo aberto que ele oferece a outros programas. Roda só num provider de assinatura Gemini, logado com o Google. O agente tem só as ferramentas do Nexus: as do agy (terminal, arquivos, web) ficam negadas nas configurações dele, então um agente com ambiente trabalha lá com as ferramentas ssh do Nexus, e o agy fica no motor. O agy guarda a conversa.",
  "Antigravity limits":
    "Limites do Antigravity",
  "The list of models is what the signed-in plan offers, so it shows only after the sign-in. Effort becomes agy's thinking level (low, medium, high, extra, max). Usage comes out of the plan's quota, shared with your own Antigravity use. The model's reasoning doesn't show in the turn. There is no fs_look. Switching an agent to or from an Antigravity engine starts a new conversation; the files and the memory stay. The conversation and the sign-in are on the motor's disk. agy is new and changes fast: since the motor always takes the newest version, an update may stop this engine until it is adjusted, without bringing the others down.":
    "A lista de modelos é a que o plano logado oferece, então só aparece depois do login. O esforço vira o nível de raciocínio do agy (low, medium, high, extra, max). O consumo sai da cota do plano, dividida com o seu uso do Antigravity. O raciocínio do modelo não aparece no turno. Não tem fs_look. Trocar um agente pra ou de um motor Antigravity começa uma conversa nova; os arquivos e a memória ficam. A conversa e o login ficam no disco do motor. O agy é novo e muda rápido: como o motor sempre pega a versão mais nova, uma atualização pode parar esse motor até ser ajustado, sem derrubar os outros.",
  "This engine runs on your Gemini subscription, signed in with Google. Create one in Providers.":
    "Esse motor roda na sua assinatura Gemini, logada com o Google. Cria uma em Providers.",
  "Only your Gemini subscriptions show: that is where this engine runs.":
    "Só aparecem as suas assinaturas Gemini: é onde esse motor roda.",
  "They come after agy's own instructions, which it lets only add to, and before Nexus's and the agent's. Empty: agy's own, with Nexus's after them. Takes effect from the next conversation.":
    "Vêm depois das instruções do próprio agy, que só deixa acrescentar, e antes das do Nexus e do agente. Vazio: as do agy, com as do Nexus depois. Vale a partir da próxima conversa.",
  'No agent uses it': 'Nenhum agente usa',
}
