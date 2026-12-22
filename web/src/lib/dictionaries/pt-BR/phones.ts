// pages/phones.tsx
export default {
  starting: 'ligando',
  'on · you are using it': 'ligado · você está usando',
  'on · {name} is using it': 'ligado · {name} está usando',
  'on · free': 'ligado · livre',
  'Phone deleted': 'Celular apagado',
  Phones: 'Celulares',
  'Each phone is a real Android (redroid, Android 15) in a container on one of the environments, with its apps, logins and files kept in a volume of its own: they stay after stopping, restarting and a deploy. The agent reads the screen as text, with what can be touched numbered, so it works with a model that cannot see images; it also sees the screen as a picture when it needs to. You watch it live, as video, and touch it with the mouse as if it were a finger.':
    'Cada celular é um Android de verdade (redroid, Android 15) num contêiner de um dos ambientes, com os apps, logins e arquivos guardados num volume só dele: ficam depois de desligar, reiniciar e de um deploy. O agente lê a tela como texto, com o que dá pra tocar numerado, então funciona com um modelo que não vê imagens; ele também vê a tela como imagem quando precisa. Você assiste ao vivo, em vídeo, e toca com o mouse como se fosse um dedo.',
  'Limits: there is no Play Store; apps come from APKs, of the files or from an address. Agents only type letters without accents, digits and the signs of an English keyboard; you type anything. Apps that refuse emulators or rooted phones (some banks) may not open. A phone uses up to {memory} of its server memory while on, and stops by itself after 30 minutes with nobody using or watching it. The environment needs Docker, adb and the binder module of the kernel; the first phone of a server downloads Android (about 2 GB).':
    'Limites: não tem Play Store; os apps vêm de APKs, dos arquivos ou de um endereço. Os agentes só digitam letras sem acento, números e os sinais de um teclado em inglês; você digita qualquer coisa. Apps que recusam emulador ou celular com root (alguns bancos) podem não abrir. Um celular usa até {memory} de memória do servidor enquanto ligado, e desliga sozinho depois de 30 minutos sem ninguém usar nem assistir. O ambiente precisa de Docker, adb e do módulo binder do kernel; o primeiro celular de um servidor baixa o Android (uns 2 GB).',
  "Security: the phone's container runs privileged on its server, which Android needs: whoever controls an app in it is close to that server. Its port is only on the server itself, never published. Do not give agents the phone where your bank is.":
    'Segurança: o contêiner do celular roda privilegiado no servidor, o que o Android exige: quem controla um app nele fica perto desse servidor. A porta dele só existe no próprio servidor, nunca publicada. Não dê aos agentes o celular onde está o seu banco.',
  'New phone': 'Novo celular',
  'on {environment}': 'em {environment}',
  'Stop (the apps stay)': 'Desligar (os apps ficam)',
  'Delete {name}, with its apps and logins?': 'Apagar {name}, com os apps e logins?',
  'No phones yet. Create one, turn it on, install and sign in to what the agents will need, and say which agents can use it.':
    'Nenhum celular ainda. Crie um, ligue, instale e entre no que os agentes vão precisar, e diga quais agentes podem usar.',
  'Phone saved': 'Celular salvo',
  "It doesn't change later. It is what agents call the phone.": 'Não muda depois. É como os agentes chamam o celular.',
  'Agents read this: say which apps are installed, which accounts are signed in and what can be done in it.':
    'Os agentes leem isto: diga quais apps estão instalados, em quais contas está logado e o que dá pra fazer nele.',
  'The server it runs on. It needs Docker, adb and the binder module.': 'O servidor onde ele roda. Precisa de Docker, adb e do módulo binder.',
  Screen: 'Tela',
  "It doesn't change later.": 'Não muda depois.',
  'Phone, 720×1440': 'Celular, 720×1440',
  'Small phone, 720×1280': 'Celular pequeno, 720×1280',
  'Large phone, 1080×1920': 'Celular grande, 1080×1920',
  'With no agent, the phone is only yours.': 'Sem agente, o celular é só seu.',
  'Android is starting: it takes up to a minute.': 'O Android está ligando: leva até um minuto.',
  'Stopped. The apps and logins are kept.': 'Desligado. Os apps e logins estão guardados.',
  '{name} is using this phone. Take over?': '{name} está usando este celular. Assumir?',
  'connecting…': 'conectando…',
  'Phone screen': 'Tela do celular',
  'Open apps': 'Apps abertos',
  'Type on the phone': 'Digitar no celular',
  'Send the text': 'Enviar o texto',
  'There is no phone {slug}.': 'Não existe celular {slug}.',
  'It is switched off: switch it on in the control to turn it on.': 'Está desativado: ative no controle pra poder ligar.',
}
