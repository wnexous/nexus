// pages/sentinels.tsx
export default {
  'the output changes': 'a saída mudar',
  'there is output': 'tiver saída',
  [`// Runs on each event of the types it listens to. Gets { event, last, secrets }:
// the event, the last output (null the 1st time) and the chosen secrets.
// What it returns is the output: a text, or JSON if it is something else. Nothing = no output.
export default async function ({ event, last, secrets }) {
  const res = await fetch("https://example.com");
  return \`example.com answered \${res.status}\`;
}
`]: `// Roda a cada evento dos tipos que ela escuta. Recebe { event, last, secrets }:
// o evento, a última saída (null na 1ª vez) e os secrets escolhidos.
// O que devolver é a saída: um texto, ou JSON se for outra coisa. Nada = sem saída.
export default async function ({ event, last, secrets }) {
  const res = await fetch("https://example.com");
  return \`example.com respondeu \${res.status}\`;
}
`,
  'Sentinel deleted': 'Sentinela apagada',
  Sentinels: 'Sentinelas',
  'A sentinel is a script, with no model, that runs on each event of the types it listens to and creates an event with the output. To run from time to time, it listens to the events of a cron.':
    'Uma sentinela é um script, sem modelo, que roda a cada evento dos tipos que ela escuta e cria um evento com a saída. Pra rodar de tempos em tempos, ela escuta os eventos de um cron.',
  "Limits: each run can last up to 1 minute, use up to 256 MB of memory and return up to 1 MB. Of what the script prints, only the first 16 KB are kept. If it fails, it runs again after 1 and 2 minutes; on the third failure the event is left pending for it, and you can try again on the events page. The script reaches the internet, but not the disk, the environment variables or the local network. It is blocked on purpose: that is where Nexus's keys, the database and the other services are. To use a key, save it in Wallets and choose it on the sentinel: in what the script returns or prints, the value of a secret (of 6 characters or more) comes out as [secret NAME].":
    'Limites: cada execução pode durar até 1 minuto, usar até 256 MB de memória e devolver até 1 MB. Do que o script imprime, ficam só os primeiros 16 KB. Se falhar, roda de novo depois de 1 e de 2 minutos; na terceira falha o evento fica pendente pra ela, e dá pra tentar de novo na tela de eventos. O script acessa a internet, mas não o disco, as variáveis de ambiente nem a rede local. É um bloqueio de propósito: é ali que ficam as chaves do Nexus, o banco e os outros serviços. Pra usar uma chave, salve em Carteiras e escolha na sentinela: no que o script devolve ou imprime, o valor de um secret (de 6 caracteres ou mais) sai como [secret NOME].',
  'New sentinel': 'Nova sentinela',
  Name: 'Nome',
  'Fires when': 'Dispara quando',
  Creates: 'Cria',
  'Last run': 'Última vez',
  Enabled: 'Ativa',
  failed: 'falhou',
  Edit: 'Editar',
  Delete: 'Apagar',
  'Delete {name}?': 'Apagar {name}?',
  'No sentinels yet. A sentinel runs a script on each event and tells you when something changes.':
    'Nenhuma sentinela ainda. Uma sentinela roda um script a cada evento e avisa quando algo muda.',
  'Sentinel saved': 'Sentinela salva',

  'Empty: sentinel.<slug>.': 'Vazio: sentinel.<slug>.',
  'Goes to: {names}': 'Vai pra: {names}',
  'No active agent subscribed to this type yet.': 'Nenhum agente ativo inscrito nesse tipo ainda.',
  'Last output forgotten: the next one will only be stored': 'Última saída esquecida: a próxima só vai ser guardada',
  Save: 'Salvar',
  "Identifies the sentinel and doesn't change later.": 'Identifica a sentinela e não muda depois.',
  'Description (optional)': 'Descrição (opcional)',
  'The events that make it run, of anyone or of one person or agent only. Takes *, as in cron.*.':
    'Os eventos que fazem ela rodar, de qualquer um ou de uma pessoa ou agente só. Aceita *, como em cron.*.',
  'Changes: compares with the last output; the 1st time it only stores it. An empty output never fires.':
    'Mudar: compara com a última saída; a 1ª vez só guarda. Uma saída vazia nunca dispara.',
  'Type of the event it creates': 'Tipo do evento que ela cria',
  'Keys it reads': 'Chaves que ela lê',
  'Wallet or key': 'Carteira ou chave',
  'Search the keys': 'Buscar nas chaves',
  'No keys yet: save them in Wallets.': 'Nenhuma chave ainda: guarde em Carteiras.',
  '{name} (deleted)': '{name} (apagada)',
  Code: 'Código',
  "TypeScript or JavaScript, on Deno. It only reaches the internet: no disk, local network or variables. Packages: import x from 'npm:package@1'.":
    "TypeScript ou JavaScript, no Deno. Só acessa a internet: nada de disco, rede local ou variáveis. Pacotes: import x from 'npm:pacote@1'.",
  'Running...': 'Rodando...',
  Test: 'Testar',
  'Forget last output': 'Esquecer última saída',
  'Test runs the code above with a test event, without saving anything or creating an event.':
    'Testar roda o código acima com um evento de teste, sem salvar nada nem criar evento.',
  'Last output': 'Última saída',
  '(empty output)': '(vazia)',
  'What it printed last time': 'O que ela imprimiu da última vez',
  Error: 'Erro',
  Output: 'Saída',
  "(empty: doesn't fire)": '(vazia: não dispara)',
  'What it printed': 'O que ela imprimiu',
}
