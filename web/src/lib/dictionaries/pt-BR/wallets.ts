// pages/wallets.tsx and components/wallet-card.tsx
export default {
  Wallets: 'Carteiras',
  'New wallet': 'Nova carteira',
  'Wallet, key or agent': 'Carteira, chave ou agente',
  'Search the wallets': 'Buscar nas carteiras',
  'Wallet saved': 'Carteira salva',
  'Wallet deleted': 'Carteira apagada',
  'Delete the wallet {name}?': 'Apagar a carteira {name}?',
  'Delete the wallet {name}, with its 1 key? There is no undo, and who uses it stops working.':
    'Apagar a carteira {name}, com a chave dela? Não tem volta, e quem usa para de funcionar.',
  'Delete the wallet {name}, with its {n} keys? There is no undo, and who uses them stops working.':
    'Apagar a carteira {name}, com as {n} chaves dela? Não tem volta, e quem usa para de funcionar.',
  'No wallets yet. A wallet keeps the keys of other services, and you put in it the agents that may use them.':
    'Nenhuma carteira ainda. Uma carteira guarda as chaves de outros serviços, e você põe nela os agentes que podem usar.',
  Store: 'Loja',
  "It goes in front of its keys' names, and doesn't change later.": 'Vai na frente do nome das chaves dela, e não muda depois.',
  'The agents read it too: say what its keys are for.': 'Os agentes também leem: diga para que servem as chaves.',
  'None: only the sentinels you give a key to use it.': 'Nenhum: só usam as sentinelas em que você escolher uma chave.',
  'Who is in the wallet uses its keys for anything they allow. Put in only who needs them.':
    'Quem está na carteira usa as chaves para tudo que elas permitem. Ponha só quem precisa.',
  'Keys of {name}': 'Chaves de {name}',
  'Change the key {name}': 'Mudar a chave {name}',
  'Last used by {name}': 'Usada por último por {name}',
  'and 1 more key': 'e mais 1 chave',
  'and {n} more keys': 'e mais {n} chaves',
  'New key': 'Nova chave',
  'New key in {name}': 'Nova chave em {name}',
  'No description': 'Sem descrição',
  'In use': 'Em uso',
  'Nobody uses it yet': 'Ninguém usa ainda',
  'only 1 sentinel': 'só 1 sentinela',
  'only {n} sentinels': 'só {n} sentinelas',
  'This wallet already has the key {name}: open it to change its value.': 'Esta carteira já tem a chave {name}: abra ela para trocar o valor.',
  'Key saved': 'Chave salva',
  'Key deleted': 'Chave apagada',
  'Last use': 'Último uso',
  Saved: 'Salva',
  Never: 'Nunca',
  'Letters, digits and _, as in API_KEY. It is the name of the variable that who uses it gets.':
    'Letras, números e _, como em API_KEY. É o nome da variável que quem usa recebe.',
  'New value': 'Novo valor',
  Value: 'Valor',
  "After saving, it isn't shown again.": 'Depois de salvo, ele não aparece mais.',
  'Delete the key {name}? There is no undo, and who uses it stops working.': 'Apagar a chave {name}? Não tem volta, e quem usa para de funcionar.',
  'Delete key': 'Apagar chave',
  "A place for the keys of other services: an API's key, a token, a password. You say what the wallet is for, put the keys in it and choose which agents may use them. The models' keys aren't here: they are in Providers.":
    'Um lugar para as chaves de outros serviços: a chave de uma API, um token, uma senha. Você diz para que serve a carteira, põe as chaves nela e escolhe quais agentes podem usar. As chaves dos modelos não ficam aqui: ficam em Providers.',
  'How an agent uses a key': 'Como um agente usa uma chave',
  "It sees the names of the keys of its wallets, never the values. When it runs a command on a server, it says which keys the command needs, and Nexus gives them to that command as environment variables. So an agent needs a server to use a key. In Claude Code's own terminal the keys aren't there: the agent runs the command through Nexus's ssh.":
    'Ele vê os nomes das chaves das carteiras dele, nunca os valores. Quando roda um comando num servidor, ele diz de quais chaves o comando precisa, e o Nexus entrega essas chaves ao comando como variáveis de ambiente. Por isso o agente precisa de um servidor para usar uma chave. No terminal próprio do Claude Code as chaves não aparecem: o agente roda o comando pelo ssh do Nexus.',
  'How a sentinel uses a key': 'Como uma sentinela usa uma chave',
  'Keys are chosen one by one on the sentinel, from any wallet, and its script reads them as secrets.NAME. It is not put in the wallet.':
    'As chaves são escolhidas uma por uma na sentinela, de qualquer carteira, e o script lê como secrets.NOME. A sentinela não entra na carteira.',
  'Who gets in': 'Quem entra',
  "You put agents in a wallet and take them out here, at any time, and it counts from their next command. An agent can't put itself in one, nor delete one that has keys: that waits for you to approve.":
    'Você põe e tira agentes da carteira aqui, quando quiser, e vale a partir do próximo comando deles. Um agente não se põe sozinho numa carteira nem apaga uma que tem chaves: isso espera você aprovar.',
  "What comes back from a command or a script has the value hidden, as [secret NAME], if it has 6 characters or more. But who may use a key can do with it all that the key allows, and a value that was cut or encoded on the way isn't recognized. The whole output of a command stays on the server, where the value isn't hidden. The values are kept in Nexus's database, as the providers' keys are.":
    'O que volta de um comando ou de um script vem com o valor escondido, como [secret NOME], se ele tiver 6 caracteres ou mais. Mas quem pode usar uma chave faz com ela tudo que ela permite, e um valor cortado ou codificado no caminho não é reconhecido. A saída inteira de um comando fica no servidor, e lá o valor não é escondido. Os valores ficam no banco do Nexus, como as chaves dos providers.',
}
