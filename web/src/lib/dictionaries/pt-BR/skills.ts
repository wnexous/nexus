// pages/skills.tsx
export default {
  'Skill created': 'Skill criada',
  'Skill {name} imported, with 1 file': 'Skill {name} importada, com 1 arquivo',
  'Skill {name} imported, with {n} files': 'Skill {name} importada, com {n} arquivos',
  'Skill deleted': 'Skill apagada',
  "Skills are instructions for kinds of task, in the format of Anthropic's Agent Skills: each one is a folder {folder} in the files, with a {file} that starts with a name and a description and then has the instructions. The agent reads the other files of the folder, like scripts and references, when the instructions say so. Scripts run on an SSH server: the agent uploads them with ssh_upload and runs them with ssh.":
    'Skills são instruções pra tipos de tarefa, no formato das Agent Skills da Anthropic: cada uma é uma pasta {folder} nos arquivos, com um {file} que começa com nome e descrição e depois traz as instruções. Outros arquivos da pasta, como scripts e referências, o agente lê quando as instruções mandam. Scripts rodam num servidor SSH: o agente sobe com ssh_upload e roda com ssh.',
  name: 'nome',
  'Every agent has every skill. Its prompt lists the name and description of each one (up to 1,024 characters per description), and it reads the rest when one fits. A new or changed skill reaches open sessions along with the next events. Agents also create and improve skills, by writing in {folder}. To edit, open the folder in the files. Import copies a folder from a GitHub repository, with up to 200 files and 50 MB; without a key, GitHub allows listing folders 60 times an hour.':
    'Todo agente tem todas as skills. O prompt dele lista o nome e a descrição de cada uma (até 1.024 caracteres por descrição), e ele lê o resto quando uma serve. Uma skill nova ou mudada chega às sessões abertas junto com os próximos eventos. Os agentes também criam e melhoram skills, escrevendo em {folder}. Pra editar, abra a pasta nos arquivos. Importar copia uma pasta de um repositório do GitHub, com até 200 arquivos e 50 MB; sem chave, o GitHub deixa listar pastas 60 vezes por hora.',
  Import: 'Importar',
  'New skill': 'Nova skill',
  Name: 'Nome',
  Description: 'Descrição',
  Files: 'Arquivos',
  "no SKILL.md: agents don't see it": 'sem SKILL.md: os agentes não veem',
  'Open in Files': 'Abrir nos arquivos',
  Delete: 'Apagar',
  'Delete the skill {name}, with its 1 file?': 'Apagar a skill {name}, com o 1 arquivo dela?',
  'Delete the skill {name}, with its {n} files?': 'Apagar a skill {name}, com os {n} arquivos dela?',
  'No skills yet. Create one, import one from GitHub, or ask an agent to write one.':
    'Nenhuma skill ainda. Crie uma, importe do GitHub, ou peça pra um agente escrever.',
  Create: 'Criar',
  'Lowercase letters, numbers and -, up to 64. It is the name of the folder.': 'Letras minúsculas, números e -, até 64. É o nome da pasta.',
  'edit-video': 'editar-video',
  'What it does and when to use it: this is what agents see to decide.': 'O que ela faz e quando usar: é isso que os agentes veem pra decidir.',
  Instructions: 'Instruções',
  'The steps, in Markdown. You create extra files in the folder afterwards.': 'O passo a passo, em Markdown. Arquivos extras você cria depois na pasta.',
  'Import skill from GitHub': 'Importar skill do GitHub',
  'Of a folder with SKILL.md, or of the SKILL.md itself.': 'De uma pasta com SKILL.md, ou do próprio SKILL.md.',
  "Optional: without it, the name in SKILL.md or the folder's is used.": 'Opcional: sem ele, vale o nome do SKILL.md ou o da pasta.',
  Skills: 'Skills',
}
