// pages/settings.tsx
export default {
  Settings: 'Configurações',
  'Settings saved': 'Configurações salvas',
  "Agents' default rules": 'Regras padrão dos agentes',
  "The start of the system prompt. Each new agent starts with a copy of these rules, which can be changed on its page. Changing them here doesn't change the agents that already exist. After the rules come the agent's slug and prompt, and the prompt files (SOUL.md, IDENTITY.md and MEMORY.md of its memory, and the MEMORY.md of each plugged-in memory).":
    'O começo do prompt de sistema. Cada agente novo começa com uma cópia destas regras, que dá pra mudar na tela dele. Mudar aqui não muda os agentes que já existem. Depois das regras vêm o slug e o prompt do agente, e os arquivos do prompt (SOUL.md, IDENTITY.md e MEMORY.md da memória dele, e o MEMORY.md de cada memória plugada).',
  'Audio transcription': 'Transcrição de áudio',
  'What transcribes the audio that comes in on WhatsApp: <provider>/<model>, as in groq/whisper-large-v3-turbo. Empty uses the first provider of the Groq kind, with whisper-large-v3-turbo. With none, the audio is saved in the files but with no text, and the event says why.':
    'Quem transcreve os áudios que chegam no WhatsApp: <provider>/<modelo>, como groq/whisper-large-v3-turbo. Vazio usa o primeiro provider do tipo Groq, com o whisper-large-v3-turbo. Sem nenhum, o áudio fica salvo nos arquivos mas sem texto, e o evento diz por quê.',
  'WhatsApp alerts': 'Avisos no WhatsApp',
  'Nexus writes to you, without going through any agent, when an agent is left waiting for the provider, fails or stops by itself: <whatsapp>:<number>, as in sales:5541999990000 (the WhatsApp that sends, from Integrations, and the number that receives, with the country code). One alert per happening, starting with [Nexus]. Empty: the alerts only show in Events (nexus.agent.*) and in the band at the top of the pages.':
    'O Nexus te escreve, sem passar por agente nenhum, quando um agente fica esperando o provider, falha ou para sozinho: <whatsapp>:<número>, como sales:5541999990000 (o WhatsApp que manda, de Integrações, e o número que recebe, com o código do país). Um aviso por acontecimento, começando com [Nexus]. Vazio: os avisos só aparecem em Eventos (nexus.agent.*) e na faixa no alto das páginas.',
  Save: 'Salvar',
}
