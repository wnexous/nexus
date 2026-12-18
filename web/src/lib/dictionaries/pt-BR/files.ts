// pages/files.tsx
export default {
  Files: 'Arquivos',
  '{dir} is memory: it is in {link}.': '{dir} é memória: fica em {link}.',
  Memories: 'Memórias',
  files: 'arquivos',
  'Public files': 'Públicos',
  'by {name}, on {date}': 'por {name}, em {date}',
  "the file no longer exists: the link doesn't open": 'o arquivo não existe mais: o link não abre',
  'Copy the link': 'Copiar o link',
  'Link copied': 'Link copiado',
  'Stop sharing': 'Parar de compartilhar',
  'What it is.': 'O que é.',
  'The work files: what you and the agents make to deliver or share, like images, PDFs, reports and documents. They are in the folder files/. Agents and people read, write and delete in any folder of it.':
    'Os arquivos de trabalho: o que você e os agentes fazem pra entregar ou compartilhar, como imagens, PDFs, relatórios e documentos. Ficam na pasta files/. Agentes e pessoas leem, escrevem e apagam em qualquer pasta dela.',
  'Actions.': 'Ações.',
  'Right-click a file or folder (or its ⋯, or a long press on a phone): open, rename, move, duplicate, download, make public, copy the path, delete. Right-click an empty spot: new folder, new file, upload files. You can drag files from the computer onto the list. Moving or duplicating a folder takes everything in it, up to 2000 files, and nothing is replaced: if a file already exists at the destination, nothing happens.':
    'Botão direito num arquivo ou pasta (ou o ⋯ dele, ou um toque longo no celular): abrir, renomear, mover, duplicar, baixar, tornar público, copiar o caminho, apagar. Botão direito no vazio: nova pasta, novo arquivo, enviar arquivos. Dá pra arrastar arquivos do computador pra lista. Mover e duplicar uma pasta vai com tudo o que tem dentro, até 2000 arquivos, e nada é substituído: se já existir um arquivo no destino, nada acontece.',
  'Public files.': 'Públicos.',
  'Open a file and tap "Make public": it gets a link anyone can open, without logging in to Nexus. Agents can too (POST /api/public). "Stop sharing" undoes it. Deleting or moving the file through Nexus removes the link; a new file in the same place is not public. An HTML page is downloaded, not opened.':
    'Abra um arquivo e toque em "Tornar público": ele ganha um link que qualquer um abre, sem entrar no Nexus. Os agentes também podem (POST /api/public). "Parar de compartilhar" desfaz. Apagar ou mover o arquivo pelo Nexus tira o link; um arquivo novo no mesmo lugar não fica público. Uma página HTML é baixada, não aberta.',
  "Memory isn't here.": 'A memória não fica aqui.',
  'It is in the folder memory/, in Memories. Memory is never public: copy here what you want to share. Names that look like secrets (.env, *.key, *.pem, id_*) are not either.':
    'Ela fica na pasta memory/, em Memórias. Memória nunca fica pública: copie pra cá o que quiser compartilhar. Nomes com cara de segredo (.env, *.key, *.pem, id_*) também não.',
  'Limits.': 'Limites.',
  'Each text file can be up to 100 KB, and a file of any type up to 20 MB. Search finds files by what they say, in chunks of up to about 1,200 characters, and agents use the same search (tool fs_search). Left out of search: what is not text, the folder files/tmp/, names that look like secrets, files over 1 MB and data (.json, .csv, .log) over 20 KB.':
    'Cada arquivo de texto pode ter até 100 KB, e um de qualquer tipo, até 20 MB. A busca acha arquivos pelo que eles dizem, em trechos de até uns 1.200 caracteres, e os agentes usam a mesma busca (tool fs_search). Ficam de fora da busca: o que não é texto, a pasta files/tmp/, nomes com cara de segredo, arquivos de mais de 1 MB e dados (.json, .csv, .log) de mais de 20 KB.',
}
