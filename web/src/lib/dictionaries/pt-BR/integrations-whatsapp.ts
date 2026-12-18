// pages/integrations/whatsapp.tsx
export default {
  'received messages': 'mensagens recebidas',
  'messages sent by the number': 'mensagens enviadas pelo número',
  'delivery and read receipts': 'confirmações de entrega e leitura',
  'online and typing': 'online e digitando',
  'archived chats': 'conversas arquivadas',
  'synced history': 'histórico sincronizado',
  calls: 'chamadas',
  "the number's connection": 'conexão do número',
  labels: 'etiquetas',
  'contacts and names': 'contatos e nomes',
  'photos and status messages': 'fotos e recados',
  groups: 'grupos',
  channels: 'canais',
  'WhatsApp numbers, through an Evolution Go server: messages become events, and agents answer with events.':
    'Números do WhatsApp, por um servidor Evolution Go: as mensagens viram eventos, e os agentes respondem com eventos.',
  '1 number': '1 número',
  '{n} numbers': '{n} números',
  '1 listening': '1 ouvindo',
  '{n} listening': '{n} ouvindo',
  'WhatsApp removed from Nexus': 'WhatsApp tirado do Nexus',

  "Each number is an instance that already exists on the Evolution Go server, already linked: Nexus doesn't create, link or delete instances. It turns what happens into {kindType} events, only of the kinds ticked on each number. The event keeps what matters in the message and leaves out what only the WhatsApp app uses (keys, hashes, thumbnails). HD video and album photos come from WhatsApp as separate messages: each becomes an event with its own file, saying which message it is part of. To answer, create a {send} event with the text: it goes to the chat of the message it answers (each incoming message already tells agents this), even when the answer goes out later, because of the result of a command or of an alarm that came from that message; or with {to}. To send a file, use {file} or {url}: it goes as a photo (JPEG, PNG, WebP), video (MP4), audio (any kind, it becomes a voice message) or document, by the file's type, or by the {type} given. A file from the files can be up to 20 MB. If it fails, it tries again after 1 and 2 minutes, and the event is left pending; what has no way to go (no chat to answer, a file that doesn't exist) is left pending at once. The agent that asked is told with a {notSent} event, and what is wrong from the start is refused before it becomes an event. For everything else, such as polls, stickers, reactions, groups and labels, use {call}, which calls any Evolution route as that number. Details in {docs}.":
    'Cada número é uma instância que já existe no servidor Evolution Go, já vinculada: o Nexus não cria, não vincula e não apaga instâncias. Ele transforma o que acontece em eventos {kindType}, só dos tipos marcados em cada número. O evento guarda o que importa da mensagem e deixa de fora o que só o app do WhatsApp usa (chaves, hashes, miniaturas). Vídeo em HD e fotos de álbum chegam do WhatsApp como mensagens à parte: cada uma vira um evento com o seu arquivo, dizendo de qual mensagem faz parte. Pra responder, crie um evento {send} com o texto: ele vai pra conversa da mensagem que responde (cada mensagem que chega já diz isso aos agentes), mesmo quando a resposta sai depois, por causa do resultado de um comando ou de um despertador que veio daquela mensagem; ou pra {to}. Pra mandar um arquivo, use {file} ou {url}: vai como foto (JPEG, PNG, WebP), vídeo (MP4), áudio (qualquer um, vira mensagem de voz) ou documento, pelo tipo do arquivo, ou pelo {type} que vier. Arquivo dos arquivos vai até 20 MB. Se falhar, tenta de novo depois de 1 e de 2 minutos, e o evento fica pendente; o que não tem como ir (sem conversa pra responder, arquivo que não existe) fica pendente na hora. O agente que pediu é avisado com um evento {notSent}, e o que já nasce errado é recusado antes de virar evento. Pra todo o resto, como enquete, figurinha, reação, grupos e etiquetas, use {call}, que chama qualquer rota da Evolution como aquele número. Detalhes em {docs}.',
  'whatsapp.<slug>.<kind>': 'whatsapp.<slug>.<tipo>',
  '{"file": "<path in the files>", "caption": ...}': '{"file": "<caminho nos arquivos>", "caption": ...}',
  "To get the events, Nexus turns on sending by WebSocket on the instance and adds the event categories the ticked kinds need. The instance's webhook, RabbitMQ and NATS stay as they are, but a webhook of its own also starts getting the added categories. It checks the instances every 30 seconds.":
    'Pra receber os eventos, o Nexus liga o envio por WebSocket na instância e acrescenta as categorias de evento que os tipos marcados precisam. Webhook, RabbitMQ e NATS da instância ficam como estão, mas um webhook dela passa a receber também as categorias acrescentadas. Ele confere as instâncias a cada 30 segundos.',
  "Limits: what comes in while Nexus isn't listening (off, restarting or without a connection to the server) is lost. An event over 100 KB keeps only the small fields (chat, id, text, file), without the message's raw JSON. Media goes to the files, never to the event, and is up to 20 MB. If the download fails, the event says why and keeps the whole message; you can fetch it again with {media} while WhatsApp still has the media (a few weeks). There is no button for that. The HD version of a video comes as another event, with its own file and a note that it is the same video. The body of a call is up to 1 MB, so media goes by URL. An agent subscribed to {all} also gets what it sent itself, as {sent}. It is an unofficial API: WhatsApp may ban numbers that send many messages to people who don't expect them.":
    'Limites: o que chega enquanto o Nexus não está ouvindo (desligado, reiniciando ou sem conexão com o servidor) se perde. Um evento com mais de 100 KB fica só com os campos pequenos (conversa, id, texto, arquivo), sem o JSON bruto da mensagem. A mídia vai pros arquivos, nunca pro evento, e tem até 20 MB. Se o download falhar, o evento diz o motivo e guarda a mensagem inteira; dá pra buscar de novo com {media} enquanto o WhatsApp ainda tiver a mídia (algumas semanas). Não tem botão pra isso. A versão HD de um vídeo chega como outro evento, com o arquivo dela e um aviso de que é o mesmo vídeo. O corpo de uma chamada tem até 1 MB, então mídia vai por URL. Um agente inscrito em {all} recebe também o que ele mesmo enviou, como {sent}. É uma API não oficial: o WhatsApp pode banir números que mandam muita mensagem pra quem não espera.',

  'Add WhatsApp': 'Adicionar WhatsApp',
  Numbers: 'Números',
  Name: 'Nome',
  State: 'Estado',
  Events: 'Eventos',
  'Last event': 'Último evento',
  Active: 'Ativo',
  connected: 'conectado',
  disconnected: 'desconectado',
  listening: 'ouvindo',
  'not listening': 'sem ouvir',
  connecting: 'conectando',
  Edit: 'Editar',
  'Remove from Nexus': 'Tirar do Nexus',
  'Remove {name} from Nexus? The instance stays on Evolution, as it is.': 'Tirar {name} do Nexus? A instância continua na Evolution, como está.',
  'No WhatsApp yet.': 'Nenhum WhatsApp ainda.',

  Save: 'Salvar',
  'Global key': 'Chave global',
  "The server's GLOBAL_API_KEY. Nexus tests it before saving, and never shows it.":
    'A GLOBAL_API_KEY do servidor. O Nexus testa antes de salvar, e nunca mostra.',

  'WhatsApp saved': 'WhatsApp salvo',
  Instance: 'Instância',
  "Loading the server's instances...": 'Carregando as instâncias do servidor...',
  'It has a webhook of another system: that webhook will also get the event categories Nexus adds.':
    'Ela tem um webhook de outro sistema: ele também vai receber as categorias de evento que o Nexus acrescentar.',
  "The server's instances that aren't in Nexus yet.": 'As instâncias do servidor que ainda não estão no Nexus.',
  Choose: 'Escolha',
  '{instance}, disconnected': '{instance}, desconectada',
  "Goes in the event types, as in whatsapp.<slug>.mensagem, and doesn't change later.":
    'Vai nos tipos de evento, como whatsapp.<slug>.mensagem, e não muda depois.',
  'Become events': 'Viram eventos',
}
