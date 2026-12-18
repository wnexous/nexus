// pages/environments/ssh.tsx
export default {
  Port: 'Porta',
  User: 'Usuário',
  'Sign in with': 'Entrar com',
  Key: 'Chave',
  Password: 'Senha',
  'Leave it empty to keep the current one. If you change the host or the port, type it again.':
    'Deixa vazio pra manter a atual. Se mudar o host ou a porta, digita de novo.',
  'Private key (optional)': 'Chave privada (opcional)',
  "Leave it empty and Nexus generates one. Then just paste the public key into the server's authorized_keys.":
    'Deixa vazio e o Nexus gera uma. Depois é só colar a chave pública no authorized_keys do servidor.',
  'Leave it empty to keep the current one.': 'Deixa vazio pra manter a atual.',
  "Forget the server's key": 'Esquecer a chave do servidor',
  'Only if it changed on purpose. Now: {fingerprint}': 'Só se ela mudou de propósito. Agora: {fingerprint}',
  'server {fingerprint}': 'servidor {fingerprint}',
  'not connected yet': 'ainda não conectou',
  'See public key': 'Ver chave pública',
  'Public key of {name}': 'Chave pública de {name}',
  "Paste it on a new line of the user's ~/.ssh/authorized_keys file on the server. Then click Test.":
    'Cola numa linha nova do arquivo ~/.ssh/authorized_keys do usuário no servidor. Depois clica em Testar.',
  'Public key copied': 'Chave pública copiada',
  Copy: 'Copiar',
  'That is a public key. Paste the private one (-----BEGIN OPENSSH PRIVATE KEY-----), or leave it empty and Nexus generates one.':
    'Isso é uma chave pública. Cola a privada (-----BEGIN OPENSSH PRIVATE KEY-----), ou deixa vazio e o Nexus gera uma.',
}
