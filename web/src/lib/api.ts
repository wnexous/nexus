import type { Sent } from '@/lib/attachments'
import { t } from '@/lib/i18n'

// User is who is logged in. must_change: its password was chosen by someone
// else, and it chooses one before anything. two_step: it logs in with a code too.
export type User = { email: string; name: string; handle: string; must_change: boolean; two_step: boolean }

// Person is a user, as the others see it.
export type Person = {
  handle: string
  email: string
  name: string
  enabled: boolean
  must_change: boolean
  two_step: boolean
  created_at: string
  last_login: string | null
  sessions: number // where it is logged in now
}

// LoginAttempt is an attempt to log in that was checked.
export type LoginAttempt = {
  id: number
  at: string
  email: string
  handle: string // '' if the email is nobody's
  ok: boolean
  why: '' | 'password' | 'code' | 'off'
  ip: string
  agent: string // the browser
}

// What the server says when a login needs the code of the authenticator app.
export const codeNeeded = 'the code of your authenticator app is needed'

// A profile: a person's or an agent's, under its handle.
export type Profile = {
  handle: string // an agent's slug, or a person's handle
  kind: 'person' | 'agent'
  name: string
  bio: string
  color: number | null // of its mark, 0 to 7; null: the one its handle gives
  mark: string // what its mark is drawn from; "": its handle
  photo: string // the path, in the files, of the photo it shows instead of its mark; "": none
  language: 'en' | 'pt-BR' // what Nexus shows a person in, and what an agent writes in
}

export type TaskStatus = 'todo' | 'doing' | 'waiting' | 'done'

// A call an agent asked for that waits, or waited, for a person.
export type Approval = {
  id: number
  agent_slug: string
  what: string // the call in a sentence
  method: string
  path: string
  body: string // the JSON the agent sent
  status: 'waiting' | 'approved' | 'denied'
  decided_by: string
  decided_at: string | null
  note: string
  answer_code: number | null
  created_at: string
}

// Work that someone asked of a profile.
export type Task = {
  id: number
  title: string
  body: string
  status: TaskStatus
  waiting_for: string
  owner: string // a handle
  requester: string // a handle
  result: string
  position: number
  created_at: string
  updated_at: string
  done_at: string | null
}

// What someone needs of someone else to go on: a conversation that waits for
// one of the two until it closes.
export type Question = {
  id: number
  title: string
  asker: string // a handle
  asked: string // a handle
  status: 'waiting' | 'resolved' | 'cancelled'
  waiting_for: string // the handle of who speaks next, "" once closed
  task_id: number | null
  closed_by: string
  created_at: string
  updated_at: string
  closed_at: string | null
}

// A question in the list, with the last thing said in it.
export type QuestionLine = Question & { last_author: string; last_text: string; last_files: Sent[] }

export type QuestionMessage = {
  id: number
  question_id: number
  author: string // a handle
  text: string
  files: Sent[]
  options: string[] // answers ready to be chosen
  created_at: string
}

export type TaskNote = { id: number; task_id: number; author: string; text: string; created_at: string }

export type DeliveryStatus = 'new' | 'pending' | 'done'

export type Delivery = {
  status: DeliveryStatus
  directed: boolean // or else by subscription
  reason?: string
  attempts?: number
  retry_at?: number // unix time
  reading?: boolean // a turn of the agent has it and has not finished
  waiting?: boolean // that turn waits for its provider
}

export type Event = {
  id: string
  seq: number // the order
  event_type: string
  context: string
  deliveries: Record<string, Delivery> // by agent
  status: DeliveryStatus
  status_context: string | null
  source: string
  person: string // the handle of the person who made it, or ''
  parent_ids: string[]
  hops: number
  created_at: string
}

export type Agent = {
  slug: string
  name: string
  prompt: string
  rules: string
  engine_slug: string | null // what makes it think: see Engine; null, unplugged
  // What its engine is, to show: they are changed in the engine. Null
  // without an engine; provider_slug also on an engine without a provider.
  engine_kind: string | null
  engine_name: string | null
  provider_slug: string | null
  model: string | null
  effort: string | null
  environment_slug: string | null // where it works: an Environment
  workdir: string // the folder its commands start in there; "" for the home
  service: boolean // it serves customers: only its memories and their conversations
  enabled: boolean
  event_types: string[]
  turn: Turn | null // its open turn, or else its last one
  jobs: Job[] // the commands it left running on servers
  wake: { at: string; note: string; created_at: string } | null // when it asked to be called again
  preamble: string // what Nexus says in front of its rules
  // What it wrote as text in its open turn, the oldest first: what it says
  // while it works. It reaches no one as a message.
  said: { at: string; text: string }[]
  plan: PlanStep[] // the plan it keeps of its work
  plan_at: string | null // when the plan last changed
}

// agentBody is what saving an agent sends, with what changes.
export function agentBody(a: Agent, changes: Partial<Agent> = {}) {
  const { name, prompt, rules, engine_slug, event_types, enabled, environment_slug, workdir } = { ...a, ...changes }
  return { name, prompt, rules, engine_slug, event_types, enabled, environment_slug: environment_slug ?? '', workdir }
}

// An engine is what makes agents think: a loop on a model of a provider.
export type Engine = {
  slug: string
  kind: string
  name: string
  provider_slug: string | null // null: unplugged, its agents wait
  model: string
  effort: string
  summary_at: number // tokens of a conversation when it is summed up; 0 for Nexus's own number
  instructions: string // what it is told before anything, in the place of its maker's own; '' keeps those
  agents: string[] // the agents on it
}

// A kind of engine, and the kinds of provider it runs on. ready tells
// whether one can run here now, and note what it runs on, or why it can't.
// installs is what an engine of the kind needs installed in the environment
// of an agent that works in one; "" for a kind that needs nothing there.
export type EngineKind = { kind: string; name: string; providers: string[]; ready: boolean; note: string; installs: string }

// What an engine that runs inside an environment finds on that machine.
export type EngineThere = { kind: string; name: string; has: string; needs: string; ok: boolean }

// The answer of testing an environment, and of installing an engine in one.
export type EnvironmentCheck = { ok: boolean; result: string; engines: EngineThere[] }

// A step of the plan an agent keeps: what it did, is doing or will do.
export type PlanStep = {
  text: string
  status: 'done' | 'doing' | 'todo'
  since?: string // when it got its status, as Nexus saw it
}

// A command that runs on an SSH server by itself.
export type Job = {
  id: string
  connection: string
  command: string
  last_line: string | null // the last it wrote, when Nexus last looked
  started_at: string
}

// A turn of an agent: it is saved as it happens, and goes on if interrupted.
export type Turn = {
  id: string
  agent_slug: string
  status: 'running' | 'waiting' | 'done' | 'failed' | 'stopped'
  reason: string | null // why it waits, failed or was stopped
  retry_at: string | null // when a waiting one goes on
  calls: number // to the model, so far
  doing: string | null // "model", "summary", or a tool and its main arguments
  doing_since: string | null
  stop: string | null // who asked it to stop
  started_at: string
  ended_at: string | null
}

// One message of a turn's journal, as the model got or wrote it.
export type TurnMessage = {
  at: string // "<session>:<seq>"
  created_at: string
  took_ms?: number
  tokens_in?: number
  tokens_out?: number
  tokens_cached?: number
  message: {
    role: 'user' | 'assistant' | 'tool'
    content: string | null | unknown[]
    tool_call_id?: string
    tool_calls?: { id: string; function: { name: string; arguments: string } }[]
  }
}

// Nexus's settings.
export type Settings = {
  agent_rules: string // the default, that each new agent copies
  audio_transcription: string // "<provider>/<model>", or "" for the first of the kind Groq
  alerts_whatsapp: string // "<whatsapp slug>:<number>" that Nexus's notices go to, or ""
}

// One account of a kind of provider, like OpenCode Go.
export type Provider = {
  slug: string
  kind: string
  name: string
  connected: boolean // has a key
}

// A kind of provider. auth is "token", a key of an API, which any engine
// may use, or "subscription", a person's plan, which only the engines made
// for it may.
// engines: the names of the kinds of engine that run on it.
// sign_in: a plan with no key, which a person signs in to by a code. sign_in_with
// alone: one with a token, whose account is signed in to only to see its limits.
export type ProviderKind = { kind: string; name: string; need_key: boolean; auth: 'token' | 'subscription'; engines: string[]; sign_in: boolean; sign_in_with: string }

// SignIn is whether a provider's plan is signed in, as the motor says.
export type SignIn = { signed_in: boolean; status: string; signing: boolean }

// SignInStart is how a sign-in goes on: a code to type on the page at url
// (ChatGPT's), or, with paste, a page whose code comes back here (Google's).
export type SignInStart = { url: string; code: string; paste: boolean }

export type Model = { id: string; name?: string }

export type Cron = {
  slug: string
  name: string
  description: string
  expression: string
  event_type: string
  enabled: boolean
  last_run_at: string | null
  next_run_at: string | null
}

export type Sentinel = {
  slug: string
  name: string
  description: string
  enabled: boolean
  code: string
  fires: 'change' | 'output'
  event_type: string // of its events
  secrets: string[] // those it may read, each as wallet/KEY
  event_types: string[] // that it runs for
  last_output: string | null // null if it never ran
  last_run_at: string | null
  last_error: string | null
  last_log: string
}

// A connection's config and info depend on its kind.
// An environment is where agents work: a Linux that Nexus reaches by SSH.
export type Environment = {
  slug: string
  kind: string
  name: string
  enabled: boolean
  config: Record<string, unknown>
  info: Record<string, unknown>
  agents: string[] // that may use it
  all_agents: boolean // every agent may, the new ones too
  homes: { agent: string; dir: string }[] // the agents that work there, each with the folder it starts in
}

// What the agents spent of the models since a moment, in tokens: cached is the
// part of read that came from the provider's cache. And what each
// subscription said last of its limits.
export type Spent = {
  since: string
  agents: { agent: string; provider: string; model: string; turns: number; calls: number; read: number; cached: number; written: number }[]
  limits: {
    provider_slug: string
    name: string // five_hour, seven_day, or of one model: seven_day_opus, model:<its name>
    used: number | null // 0 to 1; null if it wasn't told
    status: string // allowed, allowed_warning, rejected, or empty
    resets_at: string | null
    seen_at: string
  }[]
  // The plans that tell how much of them is used, to who signed in to their
  // account; error is why the last time failed.
  plans: { provider_slug: string; signed_in: boolean; account: string; asking: boolean; error: string; asked_at: string | null }[]
}

// What an environment uses of its machine, in bytes, and what it told lately.
export type Usage = {
  at: string
  now: {
    host: string
    system: string
    kernel: string
    uptime: number // seconds
    cpus: number
    cpu: number // percent of all of them
    load: number[] // of 1, 5 and 15 minutes
    memory: number
    memory_of: number
    swap: number
    swap_of: number
    disks: { mount: string; used: number; of: number }[]
    processes: { name: string; count: number; memory: number }[]
  }
  history: { at: number; cpu: number; memory: number }[]
}

// A browser: a Chrome with its own saved logins, which agents drive and
// people watch and drive.
export type Browser = {
  slug: string
  name: string
  description: string // for agents: what it is for
  enabled: boolean
  agents: string[] // that may use it
  all_agents: boolean
  idle_minutes: number // without use, it closes by itself
  keep_open: boolean // it never closes by itself, and Nexus opens it again when it finds it closed
  notifications: boolean // its sites may show notifications, and each becomes an event browser.<slug>.notification
  watchers: BrowserWatcher[] // scripts that watch its pages and tell what happens there
  memory: number // bytes its Chrome uses, 0 if closed
  disk: number // bytes of its saved data
  state: BrowserState | null // null if it is closed
  requests: BrowserRequest[] // what agents asked a person to do in it, the oldest first
}

export type BrowserState = {
  open: boolean
  tabs: BrowserTab[]
  viewers: number
  downloads: BrowserDownload[] // the last files its pages downloaded, the newest first
}

export type BrowserDownload = {
  n: number
  name: string
  size: number // 0 while it isn't known
  got: number
  state: 'coming' | 'ready' | 'failed'
  tab: number // 0 if it is gone
  at: string
}

// A tab: agents and people use a browser at once, each in a tab of theirs.
export type BrowserTab = {
  n: number
  url: string
  title: string
  current: boolean // the one that is watched, or the last one used
  loading: boolean
  width: number
  height: number
  mobile: boolean
  driver: string // who uses it now: "", user:<handle> or agent:<slug>
  agent: string // whose tab it is: the last agent that worked in it
  waiting?: string // the agent that is told when the person gives it back
  request?: string // the id of what an agent asked a person to do in it
  dialog?: { type: string; message: string }
  cursor?: { x: number; y: number; label: string } // where an agent last clicked
  taps: number // the clicks of people that ended in it
  field: boolean // the last one left the page waiting for text, as in a field
}

// A script that runs in the pages of a site and tells Nexus what happens
// there: what it tells becomes an event browser.<browser>.watch.<slug>.
export type BrowserWatcher = {
  browser_slug: string
  slug: string
  name: string
  url: string // the page to keep open; the script runs in the pages of its site
  script: string
  agents: string[] // to direct its events to
  only_changes: boolean
  max_per_hour: number
  enabled: boolean
  last_payload: string | null // what it last told
  last_event_at: string | null
  last_error: string
}

// A phone: a real Android in a container on an environment, with its apps
// and logins kept, which agents drive and people watch and touch.
export type Phone = {
  slug: string
  name: string
  description: string // for agents: what it is for
  environment: string // the environment it runs on
  port: number // of its adb, on that server's loopback
  width: number
  height: number
  dpi: number
  enabled: boolean
  agents: string[] // that may use it
  all_agents: boolean
  state: PhoneState
}

export type PhoneState = {
  running: boolean
  booting: boolean
  driver: string // "", user:<handle> or agent:<slug>: who acted last, while it counts
  waiting?: string // the agent that waits for the person to give it back
  viewers: number
}

export type Phones = { phones: Phone[]; image: string; memory: string }

// The canvas: the desk everyone shares, with windows that show pages of
// Nexus, notes of text and areas behind them, in the canvas's units.
export type CanvasItem = {
  id: number
  kind: 'window' | 'note' | 'area'
  path: string // of a window
  text: string // of a note; of an area, its name
  color: '' | 'white' | 'yellow' | 'orange' | 'red' | 'pink' | 'purple' | 'indigo' | 'blue' | 'teal' | 'green' | 'lime'
  x: number
  y: number
  w: number
  h: number
  z: number
  pinned: boolean // it stays where it is, with its size
  fit: boolean // a window as high as what it shows
  created_by: string // a person's handle or agent:<slug>
  updated_by: string
  created_at: string
  updated_at: string
}

export type CanvasPeer = { id: string; who: string; name: string; cursor?: { x: number; y: number } | null; view?: { x: number; y: number; zoom: number } | null }

export type Canvas = { items: CanvasItem[]; agents: { agent_slug: string; can_change: boolean }[]; people: CanvasPeer[] }

// tab is where it is, 0 if it isn't open.
export type BrowserRequest = { id: string; browser_slug: string; agent_slug: string; reason: string; created_at: string; tab: number }

export type BrowserAction = { id: number; at: string; actor: string; kind: string; url: string; detail: string }

export type Browsers = {
  browsers: Browser[]
  host: { chrome: string; sandbox: boolean; memory: number; memory_limit: number; disk_free: number } | null
  setup: boolean // whether this Nexus has browsers at all
  max_tabs: number
}

// How much memory the browsers used: [unix seconds, bytes], the oldest first,
// a point every step seconds while open.
export type BrowserMemory = {
  step: number
  limit: number // the container's, 0 if unknown
  container: [number, number][]
  browsers: Record<string, [number, number][]>
}

export type FileInfo = { path: string; size: number; modified: string }

// What is right inside a folder.
export type Dir = {
  folders: string[] // ending in /
  files: FileInfo[]
  more: boolean // if there was more than the server lists
}

export class ApiError extends Error {
  status: number
  raw: string // what the server said, as it said it

  constructor(status: number, message: string, raw = message) {
    super(message)
    this.status = status
    this.raw = raw
  }
}

// What the server says most often. The rest is shown as it comes.
const messages: Record<string, string> = {
  'wrong email or password': 'Wrong email or password',
  'too many attempts, wait a little': 'Too many attempts. Wait a little.',
  'log in first': 'Log in again',
  [codeNeeded]: 'Type the code from your authenticator app',
  'wrong code': 'Wrong code. Check it is the newest one in the app.',
  'wrong password': 'Wrong password',
  'this user is turned off': 'This user is turned off',
  'choose a new password first': 'Choose a new password first',
  'the password needs at least 12 characters': 'The password needs at least 12 characters',
  'the password takes up to 72 bytes': 'The password is too long: it takes up to 72 simple characters',
  'the new password is the old one': 'The new password is the same as the old one',
  "the email isn't one": "That email isn't valid",
  "you can't turn yourself off: someone else does it": "You can't turn yourself off: someone else does it",
  'only a person, logged in on the web, does this': 'Only a person logged in on the web does this',
  'already exists': 'Already exists',
  'not found': 'Not found',
  'the file changed or already exists: open it again': 'The file changed or already exists: open it again',
  'internal error': 'Server error',
  "the sign-in is kept by Codex, in the motor, which isn't set up here: Nexus needs NEXUS_ENGINE_URL and the motor it names":
    "The sign-in is kept by Codex, in the engine, which isn't set up here",
}

export async function api<T = void>(method: string, path: string, body?: unknown): Promise<T> {
  const response = await fetch('/api' + path, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  if (response.ok) {
    return (response.status === 204 ? undefined : await response.json()) as T
  }
  const error = await response.json().then(
    (e: { error: string }) => e.error,
    () => t('Error {status}', { status: response.status }),
  )
  throw new ApiError(response.status, t(messages[error] ?? error), error)
}

export type Skill = {
  name: string
  title: string
  description: string
  files: number
  modified: string
  missing: boolean
}

export type Token = {
  id: number
  name: string
  created_at: string
  last_used_at: string | null
}

export type Webhook = {
  slug: string
  name: string
  url: string
  headers: string[] // the names of its own headers; their values are never shown
  enabled: boolean
  event_types: string[]
  waiting: number // events still to send
  last_sent_at: string | null
  last_status: number | null
  last_error: string | null
}

// An integration: an outside server Nexus is joined to, one of many of its
// kind. The only kind is evolution, an Evolution Go server whose instances
// are WhatsApp numbers. Its key is never shown.
export type Integration = {
  slug: string
  kind: string
  name: string
  url: string
  app_id?: string // of a Meta app, an OAuth app's client id, or a Chatwoot account's number
  login?: 'unified' | 'instagram' // of a Meta app: how its accounts log in
  verify_token?: string // of a Meta app: to give Meta
  callback?: string // of a Meta app: where its webhooks go; of an OAuth app: where its logins come back
  privacy_url?: string // of a Meta app: the privacy policy, if Nexus serves it
  data_deletion_url?: string // of a Meta app: how to have one's data deleted, if Nexus serves it
  created_at: string
  updated_at: string
}

// An Instagram account, a professional account that logged in to a Meta app.
export type Instagram = {
  slug: string
  name: string
  integration: string
  account_id: string
  username: string
  kinds: string[]
  enabled: boolean
  subscribed: boolean
  refused: string[] // kinds Meta wouldn't subscribe it to
  token_at: string
  token_expires_at: string | null
  last_event_at: string | null
  last_error: string
}

export type Instagrams = { accounts: Instagram[]; kinds: string[]; default_kinds: string[] }

// An inbox of a Chatwoot account, served through a robot.
export type Chatwoot = {
  slug: string
  name: string
  integration: string
  inbox_id: number
  inbox_name: string
  channel: string // like WebWidget
  bot_id: number
  bot_name: string // what customers see
  enabled: boolean
  last_event_at: string | null
  last_error: string
}

// One of the account's, to choose from.
export type ChatwootInbox = { id: number; name: string; channel: string; used_by: string }

// A Google or Microsoft account, logged in to an OAuth app giving services.
export type Account = {
  slug: string
  name: string
  integration: string
  kind: string // of its app: google or microsoft
  email: string
  services: string[] // that it gave
  enabled: boolean
  mail_checked_at: string | null
  last_event_at: string | null
  last_error: string
  created_at: string
}

export type Accounts = { accounts: Account[]; services: string[] }

// A WhatsApp number, an instance that already exists in Evolution Go.
export type Whatsapp = {
  slug: string
  name: string
  integration: string // the slug of its server
  kinds: string[] // that become events whatsapp.<slug>.<kind>
  enabled: boolean // whether Nexus listens to it
  connected: boolean // linked and online
  listening: boolean // Nexus gets its events now
  phone: string
  last_event_at: string | null
  last_error: string
  instance_id: string
}

// An instance of the Evolution Go server, without its token.
export type EvolutionInstance = {
  id: string
  name: string
  connected: boolean
  phone: string
  events: string // the categories it sends
  websocket: boolean
  webhook: boolean // whether it has one, for another system
  used_by: string // the slug of its number in Nexus, or ""
}

export type Whatsapps = {
  numbers: Whatsapp[]
  kinds: string[]
  default_kinds: string[]
}

// A memory, as a card: a folder of memory/, of no agent.
// See GET /api/memories.
export type MemoryCard = {
  folder: string
  files: number // its files of memory
  tokens: number // what it puts in a prompt, an estimate
  updated: string | null
  plugged: { agent: string; writable: boolean }[] // besides its own
  contents?: (FileInfo & { prompt: boolean })[] // when one is asked for
}

// A wallet of keys of other services, with the agents that may use them.
export type Wallet = {
  slug: string
  name: string
  description: string
  agents: string[]
  sentinels: string[] // that read a key of it
  secrets: WalletSecret[]
}
export type WalletSecret = {
  key: string
  updated_at: string // when its value last changed
  used_at: string | null
  used_by: string // agent:<slug> or sentinel:<slug>
}

// A memory plugged into an agent, and what an agent's prompt carries.
export type Card = { folder: string; writable: boolean }
export type PromptFile = { path: string; card: string; writable: boolean; exists: boolean; chars: number; tokens: number }
export type AgentMemory = { cards: Card[]; files: PromptFile[]; tokens: number }

// The bucket has two folders: memory/, a folder for each memory, which the
// Memórias page shows, and files/, the rest, which is Arquivos.
export const memoryDir = 'memory/'
export const workDir = 'files/'

// memoryOf is the folder of the memory a path is in.
export function memoryOf(path: string) {
  return /^memory\/[^/]+\//.exec(path)?.[0]
}

// A file of Arquivos made public: anyone with the url opens it.
export type PublicFile = { token: string; path: string; made_by: string; created_at: string; url: string; exists: boolean }

// The cover a new memory gets, as the server writes it.
export const memoryCover = (name: string) =>
  `# ${name}\n\nThe cover of this memory: what everyone who has it plugged must always know, short and current, with dates.\n`
