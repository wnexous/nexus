// pages/integrations/chatwoot.tsx
export default {
  'Customer service': 'Atendimento',
  'Inboxes of a Chatwoot account, through a robot: what customers write becomes events, and agents answer, hand over to the team or close with events.':
    'Caixas de entrada de uma conta do Chatwoot, por um robô: o que os clientes escrevem vira evento, e os agentes respondem, passam para a equipe ou encerram com eventos.',
  'Of an administrator of the account: in Chatwoot, at the end of their profile settings. Nexus makes the robots with it, and never shows it.':
    'De um administrador da conta: no Chatwoot, no fim das configurações do perfil dele. O Nexus cria os robôs com ele, e nunca o mostra.',
  'Account number': 'Número da conta',
  "The one after /accounts/ in Chatwoot's address.": 'O que vem depois de /accounts/ no endereço do Chatwoot.',
  '1 inbox': '1 caixa',
  '{n} inboxes': '{n} caixas',
  '1 on': '1 ligada',
  '{n} on': '{n} ligadas',
  "Each inbox gets a robot, which Nexus makes in Chatwoot, and new conversations there are the robot's. What the customer writes becomes a {message} event, for the agents that listen to it. To answer, an agent creates a {send} event with the text; it can also leave a note only the team sees, hand the conversation over to the team or close it. A conversation of the team, open, is no matter of the agents: they don't hear of it nor write to the customer, until someone makes it pending again, and then it is a {returned} event. When someone of the team answers in a conversation of the robot, it becomes the team's. Details in {docs}.":
    'Cada caixa ganha um robô, que o Nexus cria no Chatwoot, e as conversas novas dela são do robô. O que o cliente escreve vira um evento {message}, para os agentes que o escutam. Para responder, o agente cria um evento {send} com o texto; ele também pode deixar uma nota que só a equipe vê, passar a conversa para a equipe ou encerrá-la. Conversa da equipe, aberta, não é assunto dos agentes: eles não ficam sabendo dela nem escrevem ao cliente, até alguém deixá-la pendente de novo, e aí vem um evento {returned}. Quando alguém da equipe responde numa conversa do robô, ela passa a ser da equipe. Detalhes em {docs}.',
  'Limits: it needs Chatwoot 4.18 or newer, and an inbox has one robot. On channels like WhatsApp, a customer can only be answered within 24 hours of their last message. While Nexus is out, as when it is updated, Chatwoot gives the conversations where a customer writes to the team.':
    'Limites: precisa do Chatwoot 4.18 ou mais novo, e cada caixa tem um robô só. Em canais como o WhatsApp, só dá para responder ao cliente até 24 horas depois da última mensagem dele. Enquanto o Nexus está fora, como numa atualização, o Chatwoot passa para a equipe as conversas em que um cliente escreve.',
  'Inbox removed from Nexus': 'Caixa removida do Nexus',
  Inboxes: 'Caixas de entrada',
  'Add inbox': 'Adicionar caixa',
  Inbox: 'Caixa',
  Robot: 'Robô',
  'Remove {name} from Nexus? Its robot goes out of Chatwoot; the inbox and its conversations stay.':
    'Remover {name} do Nexus? O robô dela sai do Chatwoot; a caixa e as conversas ficam.',
  'No inbox yet.': 'Nenhuma caixa ainda.',
  'Inbox saved': 'Caixa salva',
  "Its new conversations are the robot's from now on. An inbox with another robot is refused.":
    'As conversas novas dela passam a ser do robô a partir de agora. Uma caixa que já tem outro robô é recusada.',
  "Goes in the event types, as in chatwoot.<slug>.message, and doesn't change later.": 'Vai nos tipos de evento, como em chatwoot.<slug>.message, e não muda depois.',
  "Robot's name": 'Nome do robô',
  'Customers see it. Empty is the name above.': 'Os clientes o veem. Vazio, é o nome acima.',
}
