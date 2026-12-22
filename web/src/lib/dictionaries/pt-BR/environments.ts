// pages/environments/index.tsx
export default {
  on: 'ligado',
  'Only the agents that work in it.': 'Só os agentes que trabalham nele.',
  Connected: 'Conectou',
  "Didn't connect: {result}": 'Não conectou: {result}',
  'Environment deleted': 'Ambiente apagado',
  Environments: 'Ambientes',
  'New environment': 'Novo ambiente',
  Name: 'Nome',
  Where: 'Onde',
  'Who works here': 'Quem trabalha aqui',
  'Who can use it': 'Quem pode usar',
  Active: 'Ativo',
  All: 'Todos',
  'Test the connection': 'Testar a ligação',
  'Install engine': 'Instalar motor',
  Edit: 'Editar',
  Delete: 'Apagar',
  'Delete {name}? Whoever works in it is left with no environment. The server itself is not touched.':
    'Apagar {name}? Quem trabalha nele fica sem ambiente. O servidor em si não é tocado.',
  'No environments yet. An environment is a Linux where agents run commands and keep their work.':
    'Nenhum ambiente ainda. Um ambiente é um Linux onde os agentes rodam comandos e guardam o trabalho.',
  'Environment saved': 'Ambiente salvo',
  'Engine {name}: installed ({has})': 'Motor {name}: instalado ({has})',
  'Engine {name}: has {has}, needs {needs} or newer': 'Motor {name}: tem {has}, precisa de {needs} ou mais novo',
  'Engine {name}: not installed (needs {needs})': 'Motor {name}: não instalado (precisa de {needs})',
  'Install engine in {name}': 'Instalar motor em {name}',
  "Some engines run inside the agent's environment, and need to be installed there. The Nexus engine needs nothing: it runs in Nexus itself.":
    'Alguns motores rodam dentro do ambiente do agente, e precisam estar instalados lá. O motor Nexus não precisa de nada: roda no próprio Nexus.',
  Engine: 'Motor',
  "Installs {what} in the SSH user's home, with Anthropic's official installer. The machine needs curl, bash and internet. It takes a minute or two. If it is already there, it updates it.":
    'Instala o {what} na home do usuário do SSH, pelo instalador oficial da Anthropic. A máquina precisa de curl, bash e internet. Leva um ou dois minutos. Se já tiver, atualiza.',
  "It didn't work: {error}": 'Não deu: {error}',
  'Installed.': 'Instalado.',
  "I couldn't run the installer on this machine:": 'Não consegui rodar o instalador nessa máquina:',
  "The installer ran, but the engine didn't get ready.": 'O instalador rodou, mas o motor não ficou pronto.',
  'Installing… it takes a minute or two': 'Instalando… leva um ou dois minutos',
  Close: 'Fechar',
  'Try again': 'Tentar de novo',
  Install: 'Instalar',
  Save: 'Salvar',
  Type: 'Tipo',
  "It doesn't change later. It is how agents call the environment.": 'Não muda depois. É como os agentes chamam o ambiente.',
  'Where each agent works, and in which folder, is chosen on the agent itself, in its form. Whoever works here can already use this environment.':
    'Onde cada agente trabalha, e em que pasta, quem escolhe é o próprio agente, no cadastro dele. Quem trabalha aqui já pode usar este ambiente.',
  'What it is': 'O que é',
  'Where the agent actually works: a Linux that Nexus reaches by SSH. The agent is who it is (name, rules, memory), the engine is what makes it think, and the environment is the place. Any of the three can be swapped without touching the others. Today every environment is connected: a machine that already exists, with host, user and key or password. Creating an isolated Linux from Nexus itself does not exist yet.':
    'Onde o agente trabalha de fato: um Linux que o Nexus acessa por SSH. O agente é quem ele é (nome, regras, memória), o motor é o que faz ele pensar, e o ambiente é o lugar. Dá pra trocar qualquer um dos três sem mexer nos outros. Hoje todo ambiente é conectado: uma máquina que já existe, com host, usuário e chave ou senha. Criar um Linux isolado pelo próprio Nexus ainda não existe.',
  'Working folder': 'Pasta de trabalho',
  "Each agent works in one environment, in a folder, which it chooses in its form, on the agents page. Several agents can work in the same environment. The agent's commands in that environment start in that folder, like a program opened in a directory. It isn't a lock: it can go to other folders, and use the other environments it has. It takes a full path (/srv/shop), one inside the home (~/shop or shop) or empty, which is the home. If the folder doesn't exist on the server, the command fails and the error says so: Nexus doesn't create the folder.":
    'Cada agente trabalha em um ambiente, numa pasta, que ele escolhe no cadastro dele, na página de agentes. Vários agentes podem trabalhar no mesmo ambiente. Os comandos do agente nesse ambiente começam nessa pasta, como um programa aberto num diretório. Não é uma trava: ele pode ir pra outras pastas, e usar os outros ambientes que tiver. Aceita caminho inteiro (/srv/loja), dentro da home (~/loja ou loja) ou vazio, que é a home. Se a pasta não existir no servidor, o comando falha e o erro diz isso: o Nexus não cria a pasta.',
  'An environment counts for the agents chosen in "who can use it", for whoever works in it, and only while it is active. "All" includes the agents created later.':
    'Um ambiente vale pros agentes escolhidos em "quem pode usar", pra quem trabalha nele, e só enquanto estiver ativo. "Todos" inclui os agentes criados depois.',
  Commands: 'Comandos',
  "Every command runs detached on the server, in a folder ~/.nexus/jobs/: the agent waits up to 2 minutes; past that it moves on, and the result arrives as an ssh.<environment>.result event. A deploy or an outage of Nexus doesn't kill the command. A command has up to 24 hours: after that Nexus kills it and the event says so; if the server restarts and the command is gone, the event says it is gone. Of each output the agent gets up to 20 KB (of a larger one, the start and the end), and the whole output stays in the command's folder for 7 days. The server needs sh, nohup and a home it can write to.":
    'Todo comando roda solto no servidor, numa pasta ~/.nexus/jobs/: o agente espera até 2 minutos; passou disso ele segue, e o resultado chega como evento ssh.<ambiente>.result. Deploy ou queda do Nexus não mata o comando. Um comando tem até 24 horas: depois o Nexus mata e o evento diz isso; se o servidor reiniciar e o comando sumir, o evento diz que sumiu. De cada saída o agente recebe até 20 KB (de uma maior, o começo e o fim), e a saída inteira fica na pasta do comando por 7 dias. O servidor precisa de sh, nohup e uma home onde dê pra escrever.',
  Files: 'Arquivos',
  'The agent copies files of any type between the Nexus files and the environment, with ssh_upload (any size) and ssh_download (up to 300 MB). The copy replaces whatever is at the destination. The paths of these copies start from the home, not from the working folder.':
    'O agente copia arquivos de qualquer tipo entre os arquivos do Nexus e o ambiente, com ssh_upload (qualquer tamanho) e ssh_download (até 300 MB). A cópia substitui o que tiver no destino. Os caminhos dessas cópias partem da home, não da pasta de trabalho.',
  'The Nexus engine runs in Nexus itself and needs nothing in the environment. The Claude Agent SDK engine runs inside the environment of the agent, and needs Claude Code installed there, at the version of the engine or newer. The "Install engine" button does that when you click it: it runs the official Anthropic installer over SSH, in the home of the connection user. The machine needs curl, bash and internet. Nexus never installs anything by itself. The test button says whether the engine is already installed.':
    'O motor Nexus roda no próprio Nexus e não precisa de nada no ambiente. O motor Claude Agent SDK roda dentro do ambiente do agente, e precisa do Claude Code instalado lá, na versão do motor ou mais nova. O botão "Instalar motor" faz isso quando você clica: roda o instalador oficial da Anthropic por SSH, na home do usuário da conexão. A máquina precisa de curl, bash e internet. O Nexus nunca instala nada sozinho. O botão de testar diz se o motor já está instalado.',
  Limits: 'Limites',
  'Nexus isolates nothing in a connected environment: the agent does there everything the SSH user can do. The password or the key is kept in Nexus and never shown. In the tools and events the agent still calls the environment "connection" or "SSH server".':
    'O Nexus não isola nada num ambiente conectado: o agente faz lá tudo que o usuário do SSH pode fazer. A senha ou a chave fica guardada no Nexus e nunca é mostrada. Nas ferramentas e nos eventos o agente ainda chama o ambiente de "connection" ou "servidor SSH".',
}
