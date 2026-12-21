import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { toast } from 'sonner'
import { Field, PageTitle } from '@/components/form'
import { Notifications } from '@/components/notifications'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { api, type Settings as SettingsType } from '@/lib/api'
import { t } from '@/lib/i18n'
import { Save } from 'lucide-react'

export default function Settings() {
  const settings = useQuery({ queryKey: ['settings'], queryFn: () => api<SettingsType>('GET', '/settings') })
  return (
    <>
      <PageTitle title={t('General')} />
      <Notifications />
      {settings.data && <SettingsForm settings={settings.data} />}
    </>
  )
}

function SettingsForm({ settings }: { settings: SettingsType }) {
  const client = useQueryClient()
  const [rules, setRules] = useState(settings.agent_rules)
  const [transcription, setTranscription] = useState(settings.audio_transcription)
  const [alerts, setAlerts] = useState(settings.alerts_whatsapp)
  const save = useMutation({
    mutationFn: () =>
      api<SettingsType>('PUT', '/settings', {
        agent_rules: rules,
        audio_transcription: transcription.trim(),
        alerts_whatsapp: alerts.trim(),
      }),
    onSuccess: (saved) => {
      client.setQueryData(['settings'], saved)
      toast.success(t('Settings saved'))
    },
  })
  return (
    <form
      className="flex flex-col gap-4"
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate()
      }}
    >
      <Field
        label={t('Audio transcription')}
        info={t(
          'What transcribes the audio that comes in on WhatsApp: <provider>/<model>, as in groq/whisper-large-v3-turbo. Empty uses the first provider of the Groq kind, with whisper-large-v3-turbo. With none, the audio is saved in the files but with no text, and the event says why.',
        )}
      >
        <Input
          value={transcription}
          onChange={(e) => setTranscription(e.target.value)}
          placeholder="groq/whisper-large-v3-turbo"
          className="font-mono"
        />
      </Field>
      <Field
        label={t('WhatsApp alerts')}
        info={t(
          'Nexus writes to you, without going through any agent, when an agent is left waiting for the provider, fails or stops by itself: <whatsapp>:<number>, as in sales:5541999990000 (the WhatsApp that sends, from Integrations, and the number that receives, with the country code). One alert per happening, starting with [Nexus]. Empty: the alerts only show in Events (nexus.agent.*) and in the band over the canvas.',
        )}
      >
        <Input value={alerts} onChange={(e) => setAlerts(e.target.value)} placeholder="sales:5541999990000" className="font-mono" />
      </Field>
      <Field
        label={t("Agents' default rules")}
        info={t(
          "The start of the system prompt. Each new agent starts with a copy of these rules, which can be changed on its page. Changing them here doesn't change the agents that already exist. After the rules come the agent's slug and prompt, and the prompt files (SOUL.md, IDENTITY.md and MEMORY.md of its memory, and the MEMORY.md of each plugged-in memory).",
        )}
      >
        <Textarea
          value={rules}
          onChange={(e) => setRules(e.target.value)}
          className="field-sizing-fixed h-[50dvh] font-mono text-xs"
          required
        />
      </Field>
      <div>
        <Button
          type="submit"
          disabled={
            save.isPending ||
            (rules === settings.agent_rules && transcription === settings.audio_transcription && alerts === settings.alerts_whatsapp)
          }
        >
          <Save /> {t('Save')}
        </Button>
      </div>
    </form>
  )
}
