// pages/providers.tsx
export default {
  'Provider deleted': 'Provider apagado',
  Name: 'Nome',
  Key: 'Chave',
  Engines: 'Motores',
  '{kind} (unavailable)': '{kind} (indisponível)',
  'signed in': 'logado',
  'not signed in': 'sem login',
  'not needed': 'não precisa',
  connected: 'conectado',
  'no key': 'sem chave',
  Edit: 'Editar',
  Delete: 'Apagar',
  'To delete it, change the provider of these engines first': 'Pra apagar, troca o provider desses motores antes',
  'Delete {name}?': 'Apagar {name}?',
  'New provider': 'Novo provider',
  'API token · billed by use': 'Token de API · cobrado por uso',
  "No token providers yet. One is the API key the engines' models come from.":
    'Nenhum provider de token ainda. É a chave de API de onde vêm os modelos dos motores.',
  'Subscription · only the engine made for it uses it': 'Assinatura · só o motor feito pra ela usa',
  'Provider saved': 'Provider salvo',

  'What it is': 'O que é',
  "The accounts the models run on. What uses a provider is an engine (in Engines), and agents are tied to the engine. There can be more than one provider of the same kind, each with its own key. The key is never shown after it is saved. A provider with engines can't be deleted.":
    'As contas onde rodam os modelos. Quem usa um provider é um motor (em Motores), e os agentes se ligam ao motor. Pode ter mais de um provider do mesmo tipo, cada um com a sua chave. A chave nunca é mostrada depois de salva. Um provider com motores não pode ser apagado.',
  'API token': 'Token de API',
  "An API key (Anthropic, OpenAI, OpenCode, DeepSeek, SubQ, Groq, Abliteration). Use is billed by the provider, per token. The Nexus engine and OpenCode run on all of them except OpenAI's; the Claude Agent SDK only on Anthropic's; Codex only on OpenAI's. When creating one, the page says which engines run on each kind.":
    'Uma chave de API (Anthropic, OpenAI, OpenCode, DeepSeek, SubQ, Groq, Abliteration). O uso é cobrado pelo provider, por token. O motor Nexus e o OpenCode rodam em todos menos o da OpenAI; o Claude Agent SDK só no da Anthropic; o Codex só no da OpenAI. Na hora de criar, a tela diz quais motores rodam em cada tipo.',
  'Claude subscription': 'Assinatura Claude',
  'Your Claude plan (Pro, Max, Team). Only the Claude Agent SDK engine uses it, because there the token is used by Claude Code itself, which is the use Anthropic allows. The Nexus engine never gets this token: calling the API directly with a subscription token is forbidden and gets you banned, so Nexus refuses that combination on the page and in the API.':
    'O seu plano do Claude (Pro, Max, Team). Só o motor Claude Agent SDK usa, porque ali quem usa o token é o próprio Claude Code, que é o uso que a Anthropic permite. O motor Nexus nunca recebe esse token: chamar a API direto com token de assinatura é proibido e dá banimento, então o Nexus recusa essa combinação na tela e na API.',
  'How to get the Claude subscription token': 'Como pegar o token da assinatura Claude',
  "In a terminal with Claude Code installed and signed in to your account, run: claude setup-token. It shows a token valid for 1 year. Paste it here. Usage comes out of your plan's limit, the same as your Claude Code's.":
    'Num terminal com o Claude Code instalado e logado na sua conta, rode: claude setup-token. Ele mostra um token que vale 1 ano. Cole aqui. O consumo sai do limite do seu plano, o mesmo do seu Claude Code.',
  'ChatGPT subscription': 'Assinatura ChatGPT',
  "Your ChatGPT plan (Plus, Pro, Business). Only the Codex engine uses it. There is no key: you click Sign in with ChatGPT, Nexus shows a code, and you type that code on OpenAI's page, signed in to your account. It is Codex's own sign-in by code. What proves the sign-in stays in the motor, in this provider's folder, and never goes through Nexus. Usage comes out of your plan's limit, the same as Codex's.":
    'O seu plano do ChatGPT (Plus, Pro, Business). Só o motor Codex usa. Não tem chave: você clica em Entrar com ChatGPT, o Nexus mostra um código, e você digita esse código na página da OpenAI, logado na sua conta. É o login por código do próprio Codex. O que prova o login fica no motor, na pasta desse provider, e nunca passa pelo Nexus. O consumo sai do limite do seu plano, o mesmo do Codex.',
  'ChatGPT subscription limits': 'Limites da assinatura ChatGPT',
  "The code is valid for 15 minutes. Your account has to allow sign-in by device code (in ChatGPT's security settings), or OpenAI refuses. If the motor's disk is lost, you have to sign in again. OpenAI documents this way of using Codex on a server, but has no clause saying it may or may not be used on a server of your own, and recommends an API key for automation: this is my reading of the documentation as of Dec 15, 2026, not a guarantee. It is for your own subscription: it forbids sharing the account and reselling access, so it is not for serving other people.":
    'O código vale 15 minutos. A sua conta precisa permitir login por código de dispositivo (nas configurações de segurança do ChatGPT), senão a OpenAI recusa. Se o disco do motor for perdido, tem que entrar de novo. A OpenAI documenta esse jeito de usar o Codex num servidor, mas não tem cláusula dizendo que pode nem que não pode num servidor próprio, e recomenda chave de API pra automação: é a minha leitura da documentação de 15/12/2026, não uma garantia. Vale pra sua própria assinatura: ela proíbe compartilhar a conta e revender o acesso, então não é pra servir outras pessoas.',
  'Claude subscription limits': 'Limites da assinatura Claude',
  "It is for your own subscription, for your own agents. Anthropic doesn't allow offering your plan for other people to use through a product. The billing rule for Agent SDK use on the plans changed in 2026 and may change again: this is my reading of the documentation, not a guarantee. With a subscription, Nexus doesn't list the account's models: use opus, sonnet or haiku (the newest of each), or type the model id.":
    'Vale pra sua própria assinatura, pros seus próprios agentes. A Anthropic não permite oferecer o seu plano pra outras pessoas usarem através de um produto. A regra de cobrança do uso do Agent SDK nos planos mudou em 2026 e pode mudar de novo: é a minha leitura da documentação, não uma garantia. Com assinatura o Nexus não lista os modelos da conta: use opus, sonnet ou haiku (o mais novo de cada), ou escreva o id do modelo.',

  Save: 'Salvar',
  Access: 'Acesso',
  Subscription: 'Assinatura',
  'An API key, billed by use.': 'Uma chave de API, cobrada por uso.',
  Kind: 'Tipo',
  'Engines that run on it: {engines}.': 'Motores que rodam nele: {engines}.',
  'Engines that run on it: none.': 'Motores que rodam nele: nenhum.',
  "Doesn't change later.": 'Não muda depois.',
  'Subscription token': 'Token da assinatura',
  'API key': 'Chave de API',
  'In a terminal with Claude Code signed in, run claude setup-token and paste the token here. Valid for 1 year.':
    'Num terminal com o Claude Code logado, rode claude setup-token e cole o token aqui. Vale 1 ano.',
  'Leave empty to keep the current one.': 'Deixa vazio pra manter o atual.',
  "Once saved, it isn't shown again.": 'Depois de salvo, não aparece mais.',

  "Couldn't start the sign-in: {error}": 'Não consegui começar o login: {error}',
  '2. Type this code there. It is valid for 15 minutes.': '2. Digita lá este código. Ele vale 15 minutos.',
  Copied: 'Copiado',
  Copy: 'Copiar',
  nothing: 'nada',
  "Waiting for you to type the code... Only go on if you are the one who started this sign-in. The account has to allow sign-in by device code, in ChatGPT's security settings.":
    'Esperando você digitar o código... Só continua se foi você que começou este login. A conta precisa permitir login por código de dispositivo, nas configurações de segurança do ChatGPT.',
  'Signed in. {status}': 'Entrou. {status}',
  Done: 'Pronto',
  "Signed out of {account}":
    "Saiu do {account}",
  "Sign in again with {account}":
    "Entrar de novo com {account}",
  "Sign in with {account}":
    "Entrar com {account}",
  "Sign out of {account}":
    "Sair do {account}",
  "Sign out of {account} on {name}? The engines on it stop working until you sign in again.":
    "Sair do {account} em {name}? Os motores nele param de funcionar até você entrar de novo.",
  "No subscriptions yet. One is your Claude plan (for the Claude Agent SDK), your ChatGPT plan (for Codex) or your Gemini plan (for Antigravity).":
    "Nenhuma assinatura ainda. É o seu plano do Claude (pro Claude Agent SDK), do ChatGPT (pro Codex) ou do Gemini (pro Antigravity).",
  "Gemini subscription":
    "Assinatura Gemini",
  "Your Google AI plan (Pro, Ultra). Only the Antigravity engine uses it, which runs Google's own Antigravity CLI (agy), unchanged, as Google allows. There is no key: you click Sign in with Google, open Google's page, sign in to your account and paste here the code the page ends on (or its address). What proves the sign-in stays in the motor, in this provider's folder, and never goes through Nexus. Usage comes out of your plan's quota, the same as your Antigravity's.":
    "O seu plano do Google AI (Pro, Ultra). Só o motor Antigravity usa, que roda o próprio Antigravity CLI do Google (agy), sem mudança, como o Google permite. Não tem chave: você clica em Entrar com Google, abre a página do Google, entra na sua conta e cola aqui o código em que a página termina (ou o endereço dela). O que prova o login fica no motor, na pasta desse provider, e nunca passa pelo Nexus. O consumo sai da cota do seu plano, a mesma do seu Antigravity.",
  "Gemini subscription limits":
    "Limites da assinatura Gemini",
  "It is for your own subscription, for your own agents: Google forbids sharing or pooling a plan among people and using it as a model proxy, so it is not for serving other people. Google's FAQ allows calling agy from another program, as a tool or a subagent, which is what Nexus does: this is my reading of the terms as of Dec 20, 2026, not a guarantee. If the motor's disk is lost, you have to sign in again.":
    "Vale pra sua própria assinatura, pros seus próprios agentes: o Google proíbe dividir ou juntar um plano entre pessoas e usar ele como proxy de modelo, então não é pra servir outras pessoas. O FAQ do Google permite chamar o agy de outro programa, como ferramenta ou subagente, que é o que o Nexus faz: é a minha leitura dos termos de 20/12/2026, não uma garantia. Se o disco do motor for perdido, tem que entrar de novo.",
  "Your Claude, ChatGPT or Gemini plan. Only the engine made for it uses it.":
    "O seu plano do Claude, do ChatGPT ou do Gemini. Só o motor feito pra ele usa.",
  "No key goes here. After saving, click Sign in with {account} in the list.":
    "Aqui não vai chave. Depois de salvar, clica em Entrar com {account} na lista.",
  "Sign in with {account} on {name}":
    "Entrar com {account} em {name}",
  "Starting the sign-in...":
    "Começando o login...",
  "The sign-in ended without signing in. The engine said: {status}. Close and try again.":
    "O login terminou sem entrar. O motor disse: {status}. Fecha e tenta de novo.",
  "1. Open this page and sign in to your account: {link}":
    "1. Abre esta página e entra na sua conta: {link}",
  "2. Copy the code the page ends on (or, if it shows none, the address of the page) and paste it here.":
    "2. Copia o código em que a página termina (ou, se ela não mostrar nenhum, o endereço da página) e cola aqui.",
  "The sign-in didn't take it: {error}. Close and try again.":
    "O login não aceitou: {error}. Fecha e tenta de novo.",
  "Only go on if you are the one who started this sign-in. The page is valid for a few minutes.":
    "Só continua se foi você que começou este login. A página vale por poucos minutos.",
}
