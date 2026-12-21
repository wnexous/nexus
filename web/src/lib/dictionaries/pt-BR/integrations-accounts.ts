// pages/integrations/accounts.tsx
export default {
  'Read emails': 'Ler emails',
  'Send emails': 'Enviar emails',
  'Read files': 'Ler arquivos',
  'Change files': 'Mudar arquivos',
  'Read calendar': 'Ler agenda',
  'Change calendar': 'Mudar agenda',
  'Read contacts': 'Ler contatos',
  'Google accounts': 'Contas Google',
  'Microsoft accounts': 'Contas Microsoft',
  'Gmail, Drive, Calendar and Contacts of Google accounts, through an OAuth app of yours: connect an account choosing what to give, and agents use it; new emails become events.':
    'Gmail, Drive, Agenda e Contatos de contas Google, por um app OAuth seu: conecte uma conta escolhendo o que ela dá, e os agentes usam; email novo vira evento.',
  'Outlook, OneDrive and Calendar of Microsoft accounts, personal or work, through an app registration of yours: connect an account choosing what to give, and agents use it; new emails become events.':
    'Outlook, OneDrive e Calendário de contas Microsoft, pessoais ou de trabalho, por um registro de app seu: conecte uma conta escolhendo o que ela dá, e os agentes usam; email novo vira evento.',
  'Client secret': 'Chave secreta do cliente',
  'Of an OAuth client of the kind Web application, in Google Cloud (Google Auth Platform > Clients), in a project with the Gmail, Drive, Calendar and People APIs on. Nexus checks it, and never shows it.':
    'De um cliente OAuth do tipo Aplicativo da Web, no Google Cloud (Google Auth Platform > Clientes), num projeto com as APIs do Gmail, Drive, Calendar e People ativadas. O Nexus confere e nunca mostra.',
  'Of an app registration in Microsoft Entra (App registrations > Certificates & secrets), for accounts in any organization and personal Microsoft accounts, with a Web redirect URI. Nexus never shows it.':
    'De um registro de app no Microsoft Entra (Registros de aplicativo > Certificados e segredos), para contas de qualquer organização e contas Microsoft pessoais, com um URI de redirecionamento Web. O Nexus nunca mostra.',
  'Client ID': 'ID do cliente',
  "The OAuth client's ID, beside its secret.": 'O ID do cliente OAuth, junto da chave secreta.',
  "The integration is an OAuth app of yours, and each account is one that logged in to it, giving the services ticked: Nexus keeps its tokens, never shown, and refreshes them. Agents call the services' APIs through Nexus, which adds the token: {call}. Each new email in the inbox of an account that gave its emails becomes an {email} event within a minute, with who sent it, the subject and the text. Details in {docs}.":
    'A integração é um app OAuth seu, e cada conta é uma que entrou nele dando os serviços marcados: o Nexus guarda os tokens dela, nunca mostrados, e os renova. Os agentes chamam as APIs dos serviços pelo Nexus, que põe o token: {call}. Cada email novo na caixa de entrada de uma conta que deu os emails vira um evento {email} em até um minuto, com quem mandou, o assunto e o texto. Detalhes em {docs}.',
  "An app that wasn't verified by Google shows a warning on login, and takes up to 100 accounts: to go on, choose Advanced and go to the app. Removing an account only takes it out of Nexus: it stays connected to the app until its owner removes it in the account's settings.":
    'Um app não verificado pelo Google mostra um aviso no login, e aceita até 100 contas: para seguir, escolha Avançado e vá para o app. Tirar uma conta só a tira do Nexus: ela segue conectada ao app até o dono removê-la nas configurações da conta.',
  'Account removed from Nexus': 'Conta tirada do Nexus',
  'Account {slug} connected': 'Conta {slug} conectada',
  'In Google Cloud, in Google Auth Platform > Clients > the client, add this as an authorized redirect URI.':
    'No Google Cloud, em Google Auth Platform > Clientes > o cliente, adicione este como URI de redirecionamento autorizado.',
  'In Microsoft Entra, in App registrations > the app > Authentication, add this as a Web redirect URI.':
    'No Microsoft Entra, em Registros de aplicativo > o app > Autenticação, adicione este como URI de redirecionamento Web.',
  'Redirect URI': 'URI de redirecionamento',
  'Logins come back to Nexus at its public address: set {url} on its server first.': 'Os logins voltam ao Nexus pelo endereço público dele: defina {url} no servidor antes.',
  'Client ID: {id}': 'ID do cliente: {id}',
  'Connect account': 'Conectar conta',
  'No account yet.': 'Nenhuma conta ainda.',
  'Emails looked at {checked} · last event {event}': 'Emails olhados {checked} · último evento {event}',
  'Connected {date}': 'Conectada {date}',
  'Connect again': 'Conectar de novo',
  'Go to login': 'Ir para o login',
  'Remove {name} from Nexus? The account stays connected to the app until its owner removes it there.':
    'Tirar {name} do Nexus? A conta segue conectada ao app até o dono removê-la lá.',
  'Choose what the account gives to Nexus. Then log in to it, and it comes back here.': 'Escolha o que a conta dá ao Nexus. Depois entre nela, e ela volta pra cá.',
}
