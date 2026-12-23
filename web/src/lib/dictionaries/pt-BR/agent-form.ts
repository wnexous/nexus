// components/agent-form.tsx
export default {
  'Agent saved': 'Agente salvo',
  'New agent': 'Novo agente',
  Save: 'Salvar',
  Profile: 'Perfil',
  'Identifies the agent and does not change later. Lowercase letters, numbers, hyphen and _.':
    'Identifica o agente e não muda depois. Letras minúsculas, números, traço e _.',
  Name: 'Nome',
  'Who it is': 'O que ele é',
  'Changes to the prompt, the rules or the engine apply from the next turn, in the same conversation. A running turn ends as it began; one waiting for the provider goes on at once with the new engine.':
    'Mudanças no prompt, nas regras ou no motor valem no próximo turno, na mesma conversa. Um turno rodando termina como começou; um que espera o provider continua na hora com o motor novo.',
  Rules: 'Regras',
  'They come before the prompt above, in the system prompt. A new agent starts with a copy of the default rules, from Settings.':
    'Vêm antes do prompt acima, no prompt de sistema. Um agente novo começa com uma cópia das regras padrão, de Configurações.',
  'Use the default rules': 'Usar as regras padrão',
  "What Nexus says before the rules (you don't edit it: it changes with its environments and numbers)":
    'O que o Nexus diz antes das regras (você não edita: muda com os ambientes e números dele)',
  'How and where it works': 'Como e onde trabalha',
  Engine: 'Motor',
  'What makes it think: the model, the provider and the effort belong to the engine, and are changed in Engines.':
    'O que faz ele pensar: o modelo, o provider e o esforço são do motor, e mudam em Motores.',
  'Serves customers': 'Atende clientes',
  "For who talks with strangers, as in Chatwoot: it reads only the memories plugged into it, without writing in them, and speaks only in the conversations that reach it. It has no environment, API, browser, wallet or other file. Turning it on or off starts a new conversation with it. The default rules tell of what it doesn't have: write short ones for serving.":
    'Para quem fala com desconhecidos, como no Chatwoot: ele só lê as memórias plugadas nele, sem escrever nelas, e só fala nas conversas que chegam a ele. Não tem ambiente, API, navegador, carteira nem outro arquivo. Ligar ou desligar começa uma conversa nova com ele. As regras padrão falam do que ele não tem: escreva umas curtas, de atendimento.',
  Environment: 'Ambiente',
  "Where it works: only one. Several agents can work in the same one. With no environment, it has only Nexus's files and the environments it is allowed to use.":
    'Onde ele trabalha: um só. Vários agentes podem trabalhar no mesmo. Sem ambiente, ele só tem os arquivos do Nexus e os ambientes que deixarem ele usar.',
  None: 'Nenhum',
  '(off)': '(desligado)',
  'Working folder': 'Pasta de trabalho',
  'Its commands in this environment start here, like a program opened in a folder. It locks nothing: it can leave. Empty is the home folder. The folder must exist on the server. With an engine of the Claude Agent SDK, the CLAUDE.md and the .claude folder there also apply to it, hooks included.':
    'Os comandos dele nesse ambiente começam aqui, como um programa aberto numa pasta. Não trava nada: ele pode sair. Vazio é a home. A pasta precisa existir no servidor. Num motor do Claude Agent SDK, o CLAUDE.md e a pasta .claude que estiverem ali também valem pra ele, com os hooks.',
  '~/project': '~/projeto',
  'The events that reach it, besides those directed to it: each line is an event, of anyone or of one person or agent only. chat from an agent is what it says in the chat. Takes *, as in order.*, or just * for all of them. Each event is a call to the model.':
    'Os eventos que chegam nele, além dos direcionados a ele: cada linha é um evento, de qualquer um ou de uma pessoa ou agente só. chat de um agente é o que ele diz no chat. Aceita *, como em pedido.*, ou só * pra todos. Cada evento é uma chamada ao modelo.',
  'None: it waits, with what comes for it': 'Nenhum: ele espera, com o que chegar pra ele',
}
