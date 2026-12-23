<p align="center">
  <img src="docs/images/logo.svg" width="88" alt="Nexus">
</p>

<h1 align="center">Nexus</h1>

<p align="center">
  <b>Uma sala de controle para agentes de IA que trabalham por semanas.</b><br>
  Dê a eles memória, ferramentas, navegadores e máquinas para trabalhar. Acompanhe o trabalho, entre quando eles pedirem e nunca perca um turno.
</p>

<p align="center">
  <a href="LICENSE"><img alt="MIT" src="https://img.shields.io/badge/licen%C3%A7a-MIT-e3b24a"></a>
  <img alt="Go" src="https://img.shields.io/badge/Go-servidor-0c0f22">
  <img alt="React" src="https://img.shields.io/badge/React-app%20web-0c0f22">
  <img alt="Self-hosted" src="https://img.shields.io/badge/roda%20no%20seu%20PC-docker%20compose-0c0f22">
</p>

<p align="center">
  <a href="README.md">Read in English</a>
</p>

<p align="center">
  <img src="docs/images/home.jpg" alt="Início do Nexus: agentes trabalhando, eventos e o que precisa de você" width="900">
</p>

O Nexus roda no seu computador. Seus agentes, com a memória, os arquivos e os logins deles, ficam lá, junto com as suas chaves. Nada vai para um serviço nosso, porque não existe nenhum.

## O que ele faz

- **Agentes que não param.** Cada agente tem suas regras, memória e skills, e uma conversa longa que o Nexus resume quando cresce. Cada turno é salvo enquanto acontece: se o Nexus reiniciar ou o modelo cair, ele continua do último passo.
- **Um só barramento de eventos.** Pessoas, agentes, crons, webhooks, WhatsApp e scripts conversam por eventos. Um agente acorda com os eventos que assina e responde emitindo outros. Você vê todos.
- **O cérebro de cada agente é você quem escolhe.** O motor é o laço que faz o agente pensar:
  - o laço do próprio Nexus, com chave de API da Anthropic, OpenAI, DeepSeek, Groq, OpenCode Go ou qualquer provedor compatível com OpenAI;
  - o **Claude Agent SDK** (Claude Code);
  - o **OpenAI Codex**;
  - o **OpenCode**;
  - o **Antigravity** do Google (agy), no seu plano do Gemini.

  Dá para trocar o motor de um agente sem mexer na memória dele.
- **Trabalho de verdade em máquinas de verdade.** Conecte um Linux por SSH e o agente trabalha lá, na pasta dele. Comandos longos viram jobs que continuam depois do turno.
- **Navegadores de verdade.** Os agentes usam um Chrome real, e você assiste ao vivo. Pegue o mouse para fazer um login ou resolver um captcha, e o login fica salvo. Vigias acordam um agente quando uma página muda.
- **Memória que você lê.** A memória é feita de arquivos Markdown (`SOUL.md`, `IDENTITY.md`, `MEMORY.md` e as notas de cada dia), em cartões que você pluga nos agentes. Uma mesma memória serve a vários agentes, só para leitura ou para escrita. A busca nos arquivos é por palavras, e também por significado com um modelo local opcional.
- **Skills.** Pastas no formato de Agent Skills da Anthropic, importadas do GitHub ou escritas pelos próprios agentes.
- **Tudo mais que quem opera precisa:** quadro de tarefas, perguntas (dúvidas e aprovações, cada uma com a própria conversa), planos, crons, sentinelas (scripts Deno isolados), webhooks, tokens de API, WhatsApp pelo Evolution Go, mensagens diretas, comentários e todos os outros webhooks de uma conta do Instagram por um app da Meta, atendimento em caixas do Chatwoot, um chat que aceita imagem, áudio e documento, um mapa 3D do que está ligado em quê, usuários com login em duas etapas, e interface em português ou inglês.

<p align="center">
  <img src="docs/images/agent.jpg" alt="A página de um agente: o plano, o trabalho ao vivo e a memória" width="900">
</p>

## Começando

Você precisa do [Docker](https://docs.docker.com/get-docker/) com Compose, de uns 6 GB de memória livre e de uma chave de API de um provedor de modelos, como a [Anthropic](https://console.anthropic.com/) ou a [DeepSeek](https://platform.deepseek.com/).

```sh
git clone https://github.com/wnexous/nexus.git
cd nexus
scripts/env.sh                      # cria o .env com uma senha aleatória para cada serviço
docker compose up -d --build        # o primeiro build demora um pouco
docker compose exec -it nexus nexus user add voce@exemplo.com "Seu Nome"
```

Abra **http://localhost:8080** e entre. Depois, no app:

1. **Providers:** adicione sua chave de API.
2. **Motores:** crie um motor nesse provider e escolha um modelo.
3. **Agentes:** crie um agente nesse motor.
4. **Início:** diga oi no chat.

Para parar, rode `docker compose down`. Os dados ficam nos volumes do Docker, e `docker compose down -v` apaga tudo.

**Atualizando.** Quando sai uma versão nova, a barra lateral avisa. Para atualizar:

```sh
git pull
docker compose up -d --build
```

O Nexus pergunta ao GitHub qual é a última versão a cada 6 horas, sem enviar nenhum dado seu. Para desligar, coloque `NEXUS_UPDATE_CHECK=off` no `.env`.

<details>
<summary>Opcional: busca por significado nos arquivos</summary>

Descomente `EMBEDDINGS_URL` no `.env` e suba com `docker compose --profile search up -d`. Ele roda o [EmbeddingGemma](https://huggingface.co/google/embeddinggemma-300m) localmente (uns 330 MB, baixados na primeira vez; vale a licença do Gemma).
</details>

<details>
<summary>Mac com Apple Silicon e Windows</summary>

O serviço de navegadores usa o Google Chrome para x86-64, então num Mac com Apple Silicon o Docker o roda emulado: funciona, só que mais devagar. No Windows, use o Docker Desktop com WSL 2 e rode `scripts/env.sh` pelo WSL ou pelo Git Bash.
</details>

## Como as peças se encaixam

Três palavras formam um agente:

| | O que é | Onde |
|---|---|---|
| **Agente** | Quem ele é: nome, regras, memória, skills | Agentes, Memórias, Skills |
| **Motor** | O que o faz pensar: um laço num modelo de um provider | Motores, Providers |
| **Ambiente** | Onde ele trabalha: uma máquina Linux acessada por SSH | Ambientes |

Cada um muda sem mexer nos outros. Um agente sem ambiente funciona do mesmo jeito, com as ferramentas do próprio Nexus (arquivos, web, navegadores, eventos).

<p align="center">
  <img src="docs/images/map.jpg" alt="O mapa: cada agente com seu motor, memórias, navegadores e ambiente, ligados" width="900">
</p>

Mais detalhes em [como o Nexus funciona](docs/how-it-works.md) (em inglês) e na [API HTTP](internal/api/API.md), também servida em `/api/docs`. Os agentes usam a mesma API pela ferramenta `nexus_api`.

## Segurança

O Nexus guarda chaves dos seus modelos, dos seus servidores e dos seus logins. Trate-o assim.

- **Só no seu computador.** Do jeito que vem, ele só responde em `localhost`, e os outros serviços não têm porta. Se for expor na internet, coloque HTTPS na frente e ligue o login em duas etapas para todos (página Usuários). Se o proxy informa o endereço de quem acessa, configure `NEXUS_CLIENT_IP_HEADER`, porque os logins errados são contados por endereço.
- **Todo usuário é admin.** Todos veem e fazem tudo. Convide só quem é de confiança.
- **SSH é acesso total.** Um agente com um ambiente SSH roda comandos lá como aquele usuário. Use uma máquina ou conta feita para isso.
- **Os segredos ficam em texto puro.** Chaves de provider, credenciais de SSH e segredos ficam no banco, e o volume dos navegadores guarda cookies e logins. Proteja os volumes e os backups como senhas.
- **Agentes leem texto de terceiros.** Páginas, e-mails e mensagens de WhatsApp podem tentar manipulá-los. Dê a cada agente só as ferramentas e máquinas de que ele precisa.
  - Um agente não consegue aumentar o próprio alcance sem você. Ele precisa da sua aprovação, no Início, para criar ou mudar um ambiente, colocar um agente num ambiente, mudar quem usa um navegador, liberar uma memória só de leitura, apontar um webhook para a sua rede local ou mudar as regras de outro agente.
  - Os scripts das sentinelas rodam num contêiner isolado, que não tem nenhum segredo do Nexus.

Para relatar uma vulnerabilidade, veja o [SECURITY.md](SECURITY.md).

### Sobre assinaturas

O Nexus consegue rodar agentes numa assinatura do **Claude** ou do **ChatGPT** no lugar de uma chave de API. Antes, confira os termos do provedor:
- A documentação do Agent SDK da Anthropic diz que, sem aprovação prévia, desenvolvedores terceiros não podem oferecer login do claude.ai nem os limites dele em produtos.
- A OpenAI documenta o uso do plano do ChatGPT em apps open source e rodando localmente.

O caminho suportado é a chave de API.

## Desenvolvimento

Veja a seção [Development](README.md#development) do README em inglês.

## Licença

[MIT](LICENSE).
