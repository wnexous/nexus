// pages/users.tsx
export default {
  never: 'nunca',
  'User created. Pass the password on to the person: at the first login they choose their own.':
    'Usuário criado. Passa a senha pra pessoa: no primeiro login ela escolhe a dela.',
  'Password changed. The person was signed out everywhere and chooses another when signing in.':
    'Senha trocada. A pessoa saiu de todo lugar e escolhe outra ao entrar.',
  'Two-step login turned off: they sign in with just the password until it is turned on again':
    'Duas etapas desligadas: ela entra só com a senha até ligar de novo',
  'Signed out of all devices': 'Saiu de todos os aparelhos',
  'Password changed. The other devices were signed out.': 'Senha trocada. Os outros aparelhos saíram.',
  'Two-step login turned off': 'Duas etapas desligadas',
  Users: 'Usuários',
  'New user': 'Novo usuário',
  Person: 'Pessoa',
  Email: 'E-mail',
  'How they sign in': 'Como entra',
  'Last login': 'Último login',
  Active: 'Ativo',
  you: 'você',
  'password + code': 'senha + código',
  'password only': 'só senha',
  'temporary password': 'senha provisória',
  '1 device': '1 aparelho',
  '{n} devices': '{n} aparelhos',
  Edit: 'Editar',
  'Change my password': 'Trocar minha senha',
  'Turn off my two-step login': 'Desligar minhas duas etapas',
  'Turn on two-step login': 'Ligar duas etapas',
  'Give a new password': 'Dar uma senha nova',
  'Turn off their two-step login': 'Desligar as duas etapas dela',
  "Turn off {name}'s two-step login? It is for someone who lost their phone: they will sign in with just the password.":
    'Desligar as duas etapas de {name}? É pra quem perdeu o celular: ela passa a entrar só com a senha.',
  'Sign out of all devices': 'Sair de todos os aparelhos',
  'Sign out of all devices? You are signed out of this one too.': 'Sair de todos os aparelhos? Você sai deste também.',
  'Sign {name} out of all devices?': 'Tirar {name} de todos os aparelhos?',
  '{name} active': '{name} ativo',
  "You can't deactivate yourself": 'Você não desativa a si mesmo',
  'Deactivate {name}? They are signed out everywhere and can no longer sign in, until someone activates them again.':
    'Desativar {name}? Ela sai de todo lugar e não entra mais, até alguém ativar de novo.',
  'Login attempts': 'Tentativas de login',
  When: 'Quando',
  Who: 'Quem',
  Outcome: 'O que deu',
  'From where': 'De onde',
  Browser: 'Navegador',
  "nobody's email": 'e-mail de ninguém',
  Create: 'Criar',
  Name: 'Nome',
  'It is what the person signs in with.': 'É com ele que a pessoa entra.',
  'You pass this password on to the person. At the first login they have to choose their own.':
    'Você passa essa senha pra pessoa. No primeiro login ela é obrigada a escolher a dela.',
  'New password for {name}': 'Senha nova pra {name}',
  'Change password': 'Trocar',
  'For someone who forgot their password. The person is signed out everywhere, signs in with this one and has to choose another.':
    'Pra quem esqueceu a senha. A pessoa sai de todo lugar, entra com essa e é obrigada a escolher outra.',
  'Current password': 'Senha de agora',
  'New password': 'Senha nova',
  '12 characters or more. The other devices you are signed in on are signed out.':
    '12 caracteres ou mais. Os outros aparelhos em que você está logado saem.',
  'Turn off': 'Desligar',
  'Your password': 'Sua senha',
  'You go back to signing in with just the password.': 'Você volta a entrar só com a senha.',

  'Signed in': 'Entrou',
  'Bad password': 'Senha errada',
  'Bad code': 'Código errado',
  'User deactivated': 'Usuário desativado',

  'Temporary password': 'Senha provisória',
  '12 characters or more.': '12 caracteres ou mais.',
  'Generate one': 'Sortear uma',
  'Password copied': 'Copiada',
  Copy: 'Copiar',

  'Two-step login turned on: the next login asks for the code from the app': 'Duas etapas ligadas: o próximo login pede o código do app',
  "Besides the password, login will ask for a 6-digit code from an authenticator app on your phone (Google Authenticator, Authy, 1Password and the like). Whoever finds out your password can't get in without the phone.":
    'Além da senha, o login passa a pedir um código de 6 dígitos de um app autenticador no seu celular (Google Authenticator, Authy, 1Password e parecidos). Quem descobrir sua senha não entra sem o celular.',
  Continue: 'Continuar',
  '1. In the authenticator app, add an account by scanning this QR code.': '1. No app autenticador, adiciona uma conta lendo este QR code.',
  'Or type the key in the app': 'Ou digita a chave no app',
  "Don't keep this key anywhere else: whoever has it makes your codes.": 'Não guarda essa chave em outro lugar: quem tem ela faz os seus códigos.',
  '2. Type the code the app shows': '2. Digita o código que o app mostra',
  'It only turns on after this code: if you close now, nothing changes.': 'Só liga depois desse código: se você fechar agora, nada muda.',
  'Turn on': 'Ligar',

  'Who gets into Nexus. {equal}: each user sees and changes everything the others see (agents, providers, environments, wallets, files) and also creates, edits and deactivates users. There are no roles and no separate areas per person.':
    'Quem entra no Nexus. {equal}: cada usuário vê e mexe em tudo que os outros veem (agentes, providers, ambientes, carteiras, arquivos) e também cria, edita e desativa usuários. Não tem papéis nem áreas separadas por pessoa.',
  'Everyone is equal': 'Todo mundo é igual',
  'New user.': 'Usuário novo.',
  'Whoever creates it chooses a temporary password and passes it on to the person. At the first login they have to choose their own, and until then they see nothing. The same goes when someone gives a new password to someone who forgot theirs.':
    'Quem cria escolhe uma senha provisória e passa pra pessoa. No primeiro login ela é obrigada a escolher a dela, e até lá não vê nada. O mesmo vale quando alguém dá uma senha nova pra quem esqueceu a sua.',
  'Two-step login.': 'Duas etapas.',
  'Each person turns on their own: login then asks, besides the password, for the code from an authenticator app. Recommended for everyone, because Nexus keeps keys and access to servers. Lost your phone: another user turns off your two-step login here. If nobody can get in anymore, the {command} command on the server gives a new password and turns off two-step login.':
    'Cada um liga a sua: o login passa a pedir, além da senha, o código de um app autenticador. Recomendado pra todo mundo, porque o Nexus guarda chaves e acesso a servidores. Perdeu o celular: outro usuário desliga as suas duas etapas aqui. Se ninguém mais consegue entrar, o comando {command} no servidor dá uma senha nova e desliga as duas etapas.',
  'Deactivate.': 'Desativar.',
  'A user is not deleted: deactivated, they are signed out everywhere and can no longer sign in, and what they did keeps their name. Nobody deactivates themselves, so there is always someone left who can sign in.':
    'Um usuário não é apagado: desativado, ele sai de todo lugar e não entra mais, e o que ele fez continua com o nome dele. Ninguém desativa a si mesmo, então sempre sobra alguém que entra.',
  'Limits.': 'Limites.',
  "A password has 12 to 72 characters. A login lasts 30 days on each device. In 15 minutes, each address gets 10 wrong attempts, and each user gets 20 coming from addresses they haven't signed in from in the last 90 days; past that, wait. An address you have already signed in from isn't locked by attempts from other places. These counts reset when Nexus restarts. An app code works once, and the phone's clock can be up to 30 seconds off.":
    'A senha tem de 12 a 72 caracteres. O login dura 30 dias em cada aparelho. Em 15 minutos, cada endereço tem 10 tentativas erradas, e cada usuário tem 20 vindas de endereços de onde ele nunca entrou nos últimos 90 dias; passou disso, espera. O endereço de onde você já entrou não é travado por tentativas de outros lugares. Essas contagens zeram quando o Nexus reinicia. Um código do app vale uma vez, e o relógio do celular pode estar até 30 segundos fora.',
  'Login attempts.': 'Tentativas de login.',
  "The 100 newest, kept for 90 days. Those refused for being too many aren't on the list. There is no automatic notice of a new login.":
    'As 100 mais novas, guardadas por 90 dias. As recusadas por excesso não entram na lista. Não há aviso automático de login novo.',
  "{subject} don't touch users or passwords: only a person signed in on the browser does. An API token can still do everything else without a password or code, so look after it like a password.":
    '{subject} não mexem em usuários nem em senhas: só uma pessoa logada no navegador. Um token de API continua fazendo todo o resto sem senha nem código, então cuida dele como de uma senha.',
  'Agents and API tokens': 'Agentes e tokens de API',
}
