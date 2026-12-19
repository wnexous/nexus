// pages/integrations/instagram.tsx
export default {
  'direct messages to the account': 'mensagens diretas para a conta',
  "comments on the account's posts": 'comentários nos posts da conta',
  'Instagram professional accounts, through a Meta app: direct messages and comments become events, and agents answer with events.':
    'Contas profissionais do Instagram, por um app da Meta: mensagens diretas e comentários viram eventos, e os agentes respondem com eventos.',
  'App secret': 'Chave secreta do app',
  "The Instagram app secret, on Meta's app dashboard (Instagram > API setup with Instagram login). Nexus never shows it.":
    'A chave secreta do app do Instagram, no painel do app da Meta (Instagram > Configuração da API com login do Instagram). O Nexus nunca mostra.',
  'App ID': 'ID do app',
  "The Instagram app ID, on Meta's app dashboard, beside the secret.": 'O ID do app do Instagram, no painel do app da Meta, ao lado da chave secreta.',
  'instagram.<slug>.<kind>': 'instagram.<slug>.<tipo>',
  'The integration is a Meta app (Instagram API with Instagram Login), and each account is a professional account (business or creator) that logged in to it. Nexus turns its direct messages and comments into {kindType} events, of the kinds ticked on each account. To answer, create a {send} event with the text: it answers what it follows from, a direct message back to who wrote, or a public reply under the comment. Or say whom: {to} for a direct message, {comment} for a public reply, with {private} for a direct message to who wrote the comment. If it fails, it tries again after 1 and 2 minutes, and then the event is left pending; what Meta refuses as it is is left pending at once, and the agent that asked is told with a {notSent} event. Details in {docs}.':
    'A integração é um app da Meta (API do Instagram com login do Instagram), e cada conta é uma conta profissional (comercial ou de criador) que entrou nele. O Nexus transforma as mensagens diretas e os comentários dela em eventos {kindType}, dos tipos marcados em cada conta. Para responder, crie um evento {send} com o texto: ele responde ao que veio antes, com uma mensagem direta para quem escreveu ou uma resposta pública embaixo do comentário. Ou diga para quem: {to} para uma mensagem direta, {comment} para uma resposta pública, e {private} para uma mensagem direta para quem escreveu o comentário. Se falhar, tenta de novo depois de 1 e 2 minutos, e aí o evento fica pendente; o que a Meta recusa como está fica pendente na hora, e o agente que pediu é avisado com um evento {notSent}. Detalhes em {docs}.',
  "Limits, Meta's: a direct message has up to 1000 bytes, and goes only within 24 hours of the person's last message; a private reply to a comment is one, within 7 days of it. Comments only arrive for a public account, and once the app has Advanced Access to comments. Meta sends again what Nexus didn't get, for 36 hours; what it sends twice becomes one event. The account's token lasts 60 days, and Nexus refreshes it every week: if that fails, the account says so, and needs a new token.":
    'Limites, da Meta: uma mensagem direta tem até 1000 bytes, e só vai até 24 horas depois da última mensagem da pessoa; a resposta privada a um comentário é uma só, até 7 dias depois dele. Comentários só chegam para conta pública, e depois que o app tem Acesso Avançado a comentários. A Meta manda de novo o que o Nexus não recebeu, por 36 horas; o que ela manda duas vezes vira um evento só. O token da conta dura 60 dias, e o Nexus renova toda semana: se falhar, a conta avisa, e precisa de um token novo.',
  'Copy {what}': 'Copiar {what}',
  Copied: 'Copiado',
  "The browser didn't let it copy: select and copy it by hand": 'O navegador não deixou copiar: selecione e copie à mão',
  'Instagram account removed from Nexus': 'Conta do Instagram tirada do Nexus',
  'Meta sends its events again': 'A Meta voltou a mandar os eventos',
  "On Meta's app dashboard, in the webhooks of Instagram, set these two, and subscribe to the fields messages and comments.":
    'No painel do app da Meta, nos webhooks do Instagram, coloque estes dois e assine os campos messages e comments.',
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
  "Goes in the event types, as in instagram.<slug>.message, and doesn't change later.": 'Entra nos tipos de evento, como em instagram.<slug>.message, e não muda depois.',
  'Access token': 'Token de acesso',
  'Empty keeps the current one. Nexus refreshes it every week, and never shows it.': 'Vazio mantém o atual. O Nexus renova toda semana e nunca mostra.',
  "The account's long-lived token, which Meta's app dashboard makes when the account is added there. Nexus checks whose it is, has Meta send its events, and never shows it.":
    'O token de longa duração da conta, que o painel do app da Meta gera quando a conta é adicionada lá. O Nexus confere de quem é, pede à Meta que mande os eventos dela e nunca mostra.',
  '1 account': '1 conta',
  '{n} accounts': '{n} contas',
  '1 receiving': '1 recebendo',
  '{n} receiving': '{n} recebendo',
}
