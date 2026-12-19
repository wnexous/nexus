// pages/integrations/instagram.tsx
export default {
  'direct messages to the account': 'mensagens diretas para a conta',
  "comments on the account's posts": 'comentários nos posts da conta',
  "comments on the account's live videos, while they are live": 'comentários nas lives da conta, enquanto estão ao vivo',
  'the account @mentioned in a comment or caption': 'a conta @mencionada num comentário ou legenda',
  'a direct message edited': 'uma mensagem direta editada',
  'reactions to direct messages': 'reações a mensagens diretas',
  'a conversation passed between apps': 'uma conversa passada de um app para outro',
  'a button or ice breaker tapped': 'um botão ou quebra-gelo tocado',
  'someone came to a conversation by a link or an ad': 'alguém chegou a uma conversa por um link ou anúncio',
  "the account's direct messages seen": 'mensagens diretas da conta vistas',
  'direct messages while another app has the conversation': 'mensagens diretas enquanto outro app está com a conversa',
  "a story's numbers, when it expires (needs instagram_manage_insights)": 'os números de um story, quando ele expira (precisa de instagram_manage_insights)',
  'all fields': 'todos os campos',
  "Meta asks for these two before the app goes Live. On Meta's app dashboard, in App settings > Basic, set the first as the Privacy Policy URL, and the second as the Data deletion instructions URL, under User data deletion. They name the operator of this Nexus, and are in English or Portuguese, as the reader's browser.":
    'A Meta pede estas duas antes de o app ficar Live. No painel do app da Meta, em Configurações do app > Básico, coloque a primeira como URL da Política de Privacidade, e a segunda como URL de instruções de exclusão de dados, em Exclusão de dados do usuário. Elas dizem quem opera este Nexus, e ficam em inglês ou português, conforme o navegador de quem lê.',
  'Privacy Policy URL': 'URL da Política de Privacidade',
  'Data deletion instructions URL': 'URL de instruções de exclusão de dados',
  'Meta asks for a privacy policy and for data deletion instructions before the app goes Live. Nexus serves both, naming who runs it, once its server has {name} and {email}.':
    'A Meta pede uma política de privacidade e instruções de exclusão de dados antes de o app ficar Live. O Nexus serve as duas, dizendo quem o opera, quando o servidor tem {name} e {email}.',
  'Instagram professional accounts, through a Meta app: direct messages, comments and the rest of its webhooks become events, and agents answer with events.':
    'Contas profissionais do Instagram, por um app da Meta: mensagens diretas, comentários e o resto dos webhooks viram eventos, e os agentes respondem com eventos.',
  'App secret': 'Chave secreta do app',
  'App ID': 'ID do app',
  'instagram.<slug>.<kind>': 'instagram.<slug>.<tipo>',
  'Copy {what}': 'Copiar {what}',
  Copied: 'Copiado',
  "The browser didn't let it copy: select and copy it by hand": 'O navegador não deixou copiar: selecione e copie à mão',
  'Instagram account removed from Nexus': 'Conta do Instagram tirada do Nexus',
  'Meta sends its events again': 'A Meta voltou a mandar os eventos',
  'Callback URL': 'URL de callback',
  'Verify token': 'Token de verificação',
  'App ID: {id}': 'ID do app: {id}',
  Accounts: 'Contas',
  'Add account': 'Adicionar conta',
  receiving: 'recebendo',
  'not receiving': 'sem receber',
  'token until {date}': 'token até {date}',
  'token from {date}': 'token de {date}',
  'Have Meta send its events again': 'Pedir à Meta que mande os eventos de novo',
  "Remove {name} from Nexus? The account stays in Meta's app, as it is.": 'Tirar {name} do Nexus? A conta continua no app da Meta, como está.',
  'No Instagram account yet.': 'Nenhuma conta do Instagram ainda.',
  'Instagram account saved': 'Conta do Instagram salva',
  'Add Instagram account': 'Adicionar conta do Instagram',
  "Goes in the event types, as in instagram.<slug>.messages, and doesn't change later.": 'Entra nos tipos de evento, como em instagram.<slug>.messages, e não muda depois.',
  'Access token': 'Token de acesso',
  'Empty keeps the current one. Nexus refreshes it every week, and never shows it.': 'Vazio mantém o atual. O Nexus renova toda semana e nunca mostra.',
  "The account's long-lived token, which Meta's app dashboard makes when the account is added there. Nexus checks whose it is, has Meta send its events, and never shows it.":
    'O token de longa duração da conta, que o painel do app da Meta gera quando a conta é adicionada lá. O Nexus confere de quem é, pede à Meta que mande os eventos dela e nunca mostra.',
  '1 account': '1 conta',
  '{n} accounts': '{n} contas',
  '1 receiving': '1 recebendo',
  '{n} receiving': '{n} recebendo',
  "On Meta's app dashboard: with Unified Login, the Meta app's secret (App settings > Basic); with Instagram Login, the Instagram app's. It checks the webhooks, and Nexus never shows it.":
    'No painel do app da Meta: com Login unificado, a chave secreta do app da Meta (Configurações do app > Básico); com Login do Instagram, a do app do Instagram. Ela confere os webhooks, e o Nexus nunca mostra.',
  Login: 'Login',
  'Unified Login': 'Login unificado',
  'Instagram Login': 'Login do Instagram',
  "As the API setup is called on Meta's app dashboard. New Meta apps only have Unified Login. It doesn't change later.":
    'Como a configuração da API se chama no painel do app da Meta. Apps novos da Meta só têm o Login unificado. Não muda depois.',
  "On Meta's app dashboard, beside the secret: the Meta app's, or with Instagram Login, the Instagram app's.":
    'No painel do app da Meta, ao lado da chave secreta: o do app da Meta, ou, com Login do Instagram, o do app do Instagram.',
  "The integration is a Meta app, and each account is a professional account (business or creator) that logged in to it: with Unified Login, by a token of a system user it is assigned to, which doesn't expire; with Instagram Login, by its own token. Nexus turns what Meta's webhooks send of it into {kindType} events, a kind for each webhook field, as Meta names it, of the fields ticked on each account. To answer, create a {send} event with the text: it answers what it follows from, a public reply under a comment, or else a direct message back to who wrote, reacted or tapped. Or say whom: {to} for a direct message, {comment} for a public reply, with {private} for a direct message to who wrote the comment. If it fails, it tries again after 1 and 2 minutes, and then the event is left pending; what Meta refuses as it is is left pending at once, and the agent that asked is told with a {notSent} event. Details in {docs}.":
    'A integração é um app da Meta, e cada conta é uma conta profissional (comercial ou de criador) que entrou nele: com Login unificado, por um token de um usuário do sistema a quem ela foi atribuída, que não expira; com Login do Instagram, pelo próprio token. O Nexus transforma o que os webhooks da Meta mandam dela em eventos {kindType}, um tipo para cada campo de webhook, com o nome que a Meta dá, dos campos marcados em cada conta. Para responder, crie um evento {send} com o texto: ele responde ao que o originou, com uma resposta pública embaixo de um comentário, ou então uma mensagem direta de volta para quem escreveu, reagiu ou tocou. Ou diga para quem: {to} para uma mensagem direta, {comment} para uma resposta pública, e {private} para uma mensagem direta para quem escreveu o comentário. Se falhar, tenta de novo depois de 1 e 2 minutos, e aí o evento fica pendente; o que a Meta recusa como está fica pendente na hora, e o agente que pediu é avisado com um evento {notSent}. Detalhes em {docs}.',
  "Limits, Meta's: a direct message has up to 1000 bytes, and goes only within 24 hours of the person's last message; a private reply to a comment is one, within 7 days of it. Comments and mentions only arrive for a public account, and once the app has Advanced Access to comments. Meta sends no webhook until the app is Live. A field the token has no permission for makes Meta refuse the account's subscription. Meta sends again what Nexus didn't get, for 36 hours; what it sends twice becomes one event. A token of Instagram Login lasts 60 days, and Nexus refreshes it every week: if that fails, the account says so, and needs a new token.":
    'Limites, da Meta: uma mensagem direta tem até 1000 bytes, e só vai até 24 horas depois da última mensagem da pessoa; a resposta privada a um comentário é uma só, até 7 dias depois dele. Comentários e menções só chegam para conta pública, e depois que o app tem Acesso Avançado a comentários. A Meta não manda nenhum webhook antes de o app estar Live. Um campo para o qual o token não tem permissão faz a Meta recusar a assinatura da conta. A Meta manda de novo o que o Nexus não recebeu, por 36 horas; o que ela manda duas vezes vira um evento só. Um token do Login do Instagram dura 60 dias, e o Nexus renova toda semana: se falhar, a conta avisa, e precisa de um token novo.',
  "On Meta's app dashboard, in Use cases > Manage messaging & content on Instagram > API setup with Unified login > Configure webhooks, set these two, and subscribe to the fields the accounts take.":
    'No painel do app da Meta, em Casos de uso > Gerenciar mensagens e conteúdo no Instagram > Configuração da API com login unificado > Configurar webhooks, coloque estes dois e assine os campos que as contas recebem.',
  "On Meta's app dashboard, in Use cases > Manage messaging & content on Instagram > API setup with Instagram login > Configure webhooks, set these two, and subscribe to the fields the accounts take.":
    'No painel do app da Meta, em Casos de uso > Gerenciar mensagens e conteúdo no Instagram > Configuração da API com login do Instagram > Configurar webhooks, coloque estes dois e assine os campos que as contas recebem.',
  "token doesn't expire": 'token não expira',
  'Empty keeps the current one. A new one must be of the same account. Nexus never shows it.': 'Vazio mantém o atual. Um novo tem que ser da mesma conta. O Nexus nunca mostra.',
  "The system user's token, which the app's Facebook Login for Business configuration makes (API setup with Unified login > Generate token), with the account assigned. It doesn't expire. Nexus checks whose it is, has Meta send the account's events, and never shows it.":
    'O token do usuário do sistema, que a configuração do Login do Facebook para Empresas do app gera (Configuração da API com login unificado > Gerar token), com a conta atribuída. Não expira. O Nexus confere de quem é, pede à Meta que mande os eventos da conta e nunca mostra.',
  'Instagram account': 'Conta do Instagram',
  'Its username, when the token is of several accounts. Empty takes the only one.': 'O nome de usuário dela, quando o token é de várias contas. Vazio pega a única.',
}
