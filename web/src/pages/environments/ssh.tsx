import { useState } from 'react'
import { toast } from 'sonner'
import { Field } from '@/components/form'
import { Button } from '@/components/ui/button'
import { Modal } from '@/components/modal'
import { Input } from '@/components/ui/input'
import { NativeSelect, NativeSelectOption } from '@/components/ui/native-select'
import { Switch } from '@/components/ui/switch'
import { Textarea } from '@/components/ui/textarea'
import type { Environment } from '@/lib/api'
import { t } from '@/lib/i18n'
import type { Kind } from './kinds'

type Config = { host: string; port: number; user: string; auth: 'key' | 'password' }
type Info = { public_key?: string; host_key?: string; fingerprint?: string }

function Fields({ environment }: { environment?: Environment }) {
  const config = environment?.config as Config | undefined
  const info = environment?.info as Info | undefined
  const [auth, setAuth] = useState(config?.auth ?? 'key')
  const changingAuth = auth !== config?.auth
  return (
    <>
      <div className="grid grid-cols-[1fr_6rem] gap-2">
        <Field label="Host">
          <Input name="host" defaultValue={config?.host} placeholder="192.168.1.10" required />
        </Field>
        <Field label={t('Port')}>
          <Input name="port" type="number" min={1} max={65535} defaultValue={config?.port ?? 22} required />
        </Field>
      </div>
      <Field label={t('User')}>
        <Input name="user" defaultValue={config?.user} required />
      </Field>
      <Field label={t('Sign in with')}>
        <NativeSelect name="auth" className="w-full" value={auth} onChange={(e) => setAuth(e.target.value as Config['auth'])}>
          <NativeSelectOption value="key">{t('Key')}</NativeSelectOption>
          <NativeSelectOption value="password">{t('Password')}</NativeSelectOption>
        </NativeSelect>
      </Field>
      {auth === 'password' ? (
        <Field
          label={t('Password')}
          hint={changingAuth ? undefined : t('Leave it empty to keep the current one. If you change the host or the port, type it again.')}
        >
          <Input name="secret" type="password" autoComplete="off" required={changingAuth} />
        </Field>
      ) : (
        <Field
          label={t('Private key (optional)')}
          hint={
            changingAuth
              ? t("Leave it empty and Nexus generates one. Then just paste the public key into the server's authorized_keys.")
              : t('Leave it empty to keep the current one.')
          }
        >
          <Textarea name="secret" rows={3} className="font-mono text-xs" placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" />
        </Field>
      )}
      {info?.fingerprint && (
        <Field label={t("Forget the server's key")} hint={t('Only if it changed on purpose. Now: {fingerprint}', { fingerprint: info.fingerprint })}>
          <Switch name="forget_host_key" />
        </Field>
      )}
    </>
  )
}

function Info({ environment }: { environment: Environment }) {
  const info = environment.info as Info
  const [showing, setShowing] = useState(false)
  return (
    <div className="space-y-1 text-xs text-muted-foreground">
      {info.fingerprint ? (
        <p className="max-w-56 truncate font-mono" title={info.fingerprint}>
          {t('server {fingerprint}', { fingerprint: info.fingerprint })}
        </p>
      ) : (
        <p>{t('not connected yet')}</p>
      )}
      {info.public_key && (
        <Button size="xs" variant="outline" onClick={() => setShowing(true)}>
          {t('See public key')}
        </Button>
      )}
      {showing && info.public_key && (
        <Modal
          size="lg"
          title={t('Public key of {name}', { name: environment.name })}
          description={t("Paste it on a new line of the user's ~/.ssh/authorized_keys file on the server. Then click Test.")}
          onClose={() => setShowing(false)}
        >
          <Textarea
            readOnly
            rows={3}
            className="font-mono text-xs break-all"
            value={info.public_key}
            onFocus={(e) => e.currentTarget.select()}
          />
          {/* the clipboard only works on https or localhost */}
          {navigator.clipboard && (
            <Button
              onClick={() =>
                navigator.clipboard.writeText(info.public_key + '\n').then(() => toast.success(t('Public key copied')))
              }
            >
              {t('Copy')}
            </Button>
          )}
        </Modal>
      )}
    </div>
  )
}

export const ssh: Kind = {
  name: 'SSH',
  summary: (c) => {
    const config = c.config as Config
    return `${config.user}@${config.host}${config.port === 22 ? '' : ':' + config.port}`
  },
  Fields,
  read: (f) => {
    if (f.auth === 'key' && /^(ssh-|ecdsa-)/.test(f.secret?.trim() ?? '')) {
      throw new Error(
        t('That is a public key. Paste the private one (-----BEGIN OPENSSH PRIVATE KEY-----), or leave it empty and Nexus generates one.'),
      )
    }
    return {
      config: {
        host: f.host.trim(),
        port: Number(f.port),
        user: f.user.trim(),
        auth: f.auth,
        ...(f.forget_host_key === 'on' && { forget_host_key: true }),
      },
      // a password stays as it is; a key needs its last line break
      secret: f.auth === 'password' ? (f.secret ?? '') : f.secret?.trim() ? f.secret.trim() + '\n' : '',
    }
  },
  Info,
}
