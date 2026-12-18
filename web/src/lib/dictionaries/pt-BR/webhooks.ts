// pages/webhooks.tsx
export default {
  'Test sent: it answered {status}': 'Teste enviado: respondeu {status}',
  'The test failed: {error}': 'O teste falhou: {error}',
  'Webhook deleted': 'Webhook apagado',
  "Each event of the types the webhook listens to goes in a POST, as JSON, to its URL. Not answering within 15 seconds, or answering with a status outside 2xx, counts as a failure. If it fails, it tries again after 1, 2, 4 and 8 minutes. On the fifth failure, it gives up on that event. Webhooks don't change the status of events. Details in {docs}.":
    'Cada evento dos tipos que o webhook escuta vai num POST, em JSON, pra URL dele. Conta como falha não responder em 15 segundos ou responder com status fora de 2xx. Se falhar, tenta de novo depois de 1, 2, 4 e 8 minutos. Na quinta falha, desiste daquele evento. Webhooks não mudam o status dos eventos. Detalhes em {docs}.',
  'New webhook': 'Novo webhook',
  Name: 'Nome',
  'Listens to': 'Escuta',
  'Last send': 'Último envio',
  Active: 'Ativo',
  failed: 'falhou',
  '1 event waiting': '1 evento esperando',
  '{n} events waiting': '{n} eventos esperando',
  'Send test': 'Enviar teste',
  Edit: 'Editar',
  Delete: 'Apagar',
  'Delete {name}?': 'Apagar {name}?',
  'No webhooks yet. A webhook sends each event of the chosen types to a URL.':
    'Nenhum webhook ainda. Um webhook manda cada evento dos tipos escolhidos pra uma URL.',
  'Webhook saved': 'Webhook salvo',
  Save: 'Salvar',
  "Identifies the webhook and doesn't change later.": 'Identifica o webhook e não muda depois.',
  'https://example.com/webhook': 'https://exemplo.com/webhook',
  'Event types it gets, separated by comma or space. Takes *, as in order.*, or just *.':
    'Tipos de evento que ele recebe, separados por vírgula ou espaço. Aceita *, como em pedido.*, ou só *.',
  'order.*': 'pedido.*',
  Headers: 'Headers',
  'Header name': 'Nome do header',
  'Value of {name}': 'Valor de {name}',
  'the header': 'o header',
  'keeps the current one': 'mantém o atual',
  'type it again: the URL changed': 'digite de novo: a URL mudou',
  'Remove header': 'Tirar header',
  'Add header': 'Adicionar header',
  'Sent with each event, as the place it posts to wants them: an Authorization, an API key. Their values are never shown again.':
    'Vão em cada envio, do jeito que o destino pede: um Authorization, uma chave de API. Os valores nunca mais aparecem.',
}
