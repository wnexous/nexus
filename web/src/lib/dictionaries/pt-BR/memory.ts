// components/memory.tsx
export default {
  'Rules and instructions': 'Regras e instruções',
  'Memory in the prompt': 'Memória no prompt',
  Memory: 'Memória',
  '~{n} tokens in every call': '~{n} tokens em toda chamada',
  'Memory in the prompt: about {n} tokens': 'Memória no prompt: cerca de {n} tokens',
  'How {name} is plugged in': 'Como {name} fica plugada',
  'read only': 'só lê',
  'reads and writes': 'lê e escreve',
  'Unplug from {name}': 'Tirar de {name}',
  'Plug in a memory': 'Plugar memória',
  'Plug a memory into {name}': 'Plugar memória em {name}',
  'Plug in': 'Plugar',
  'That memory is already plugged in': 'Essa memória já está plugada',
  'The name of a memory, like clients or wolf. Typing a name that does not exist creates the memory memory/<name>/, with a cover.':
    'O nome de uma memória, como clientes ou wolf. Escrevendo um nome que não existe, cria a memória memory/<nome>/, com uma capa.',
  clients: 'clientes',
  How: 'Como',
  'Read only: the agent reads and searches it, but does not write in it. Reads and writes: it also takes notes there.':
    'Só lê: o agente lê e busca, mas não escreve nela. Lê e escreve: ele também anota ali.',
  'What it is.': 'O que é.',
  'Each memory is a card, like a memory card: a whole folder, like a bucket of its own. Its cover (SOUL.md, IDENTITY.md and MEMORY.md, whichever it has) goes into the prompt of every agent the card is plugged into; the rest of the folder the agent reads and searches when it needs to. The bar shows how much each part takes up in the prompt at every call: the bigger it is, the more each call costs and the less is left for the conversation.':
    'Cada memória é um cartão, como um cartão de memória: uma pasta inteira, como um bucket só dela. A capa (SOUL.md, IDENTITY.md e MEMORY.md, os que ela tiver) entra no prompt de todo agente em que o cartão está plugado; o resto da pasta ele lê e busca quando precisa. A barra mostra quanto cada parte ocupa no prompt em toda chamada: quanto maior, mais cada chamada custa e menos sobra pra conversa.',
  'No owner.': 'Sem dono.',
  "No memory belongs to an agent: a new agent gets a new memory with its name, plugged in, but it can be unplugged, swapped, or plugged into others too. Plugging in another agent's memory brings its manner along (the SOUL). To share one, plug it into several. An agent with no memory plugged in keeps nothing between conversations. The lit contacts at the foot of the card say it is in use. Memory does not show in Files and is never public.":
    'Nenhuma memória é de um agente: um agente novo ganha uma memória nova com o nome dele, plugada, mas dá pra tirar, trocar ou plugar a mesma em outros. Plugar a memória de outro traz o jeito dele junto (o SOUL). Pra dividir, plugue a mesma em vários. Um agente sem nenhuma memória plugada não guarda nada entre conversas. Os contatos acesos no pé do cartão dizem que ele está em uso. A memória não aparece em Arquivos e nunca fica pública.',
  'Read only, or reads and writes.': 'Só lê ou lê e escreve.',
  'Read only: Nexus refuses if the agent tries to write in it. Reads and writes: it takes notes there too. When someone changes the cover, the agent is told on its next turn; when the card is unplugged, it is told the card no longer applies.':
    'Só lê: o Nexus recusa se o agente tentar escrever nele. Lê e escreve: ele anota ali também. Quando alguém muda a capa, o agente é avisado no turno seguinte; tirando o cartão, ele é avisado que não vale mais.',
  'A fact that changes.': 'Fato que muda.',
  'The agents\' rule says to replace the value in the cover, with the date, and to note on that day "changed from A to B", without deleting the old note.':
    'A regra dos agentes manda trocar o valor na capa com a data e anotar no dia "mudou de A pra B", sem apagar a nota antiga.',
  'Limits.': 'Limites.',
  'There is no size limit, only the count. The count is an estimate (one token per 4 characters), and each file goes into the prompt with up to 20 thousand characters. It does not count the tools or the conversation. Up to 30 cards plugged into each agent. An agent that plugs a card into another waits for a person to approve.':
    'Não tem limite de tamanho, só a contagem. A contagem é estimada (um token a cada 4 caracteres) e cada arquivo entra no prompt com até 20 mil caracteres. Não conta as ferramentas nem a conversa. Até 30 cartões plugados por agente. Um agente que pluga cartão em outro espera uma pessoa aprovar.',
}
