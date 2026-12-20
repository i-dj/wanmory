import { CircleCheck } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Modal'
import { inputClass } from '@/components/ui/Field'
import { cx } from '@/lib/cx'
import { feedbackOn, sendFeedback } from '@/lib/report'
import SettingsCard from './SettingsCard'
import { t } from '@/i18n'

// FeedbackCard 是设置页的「反馈问题」：写几句话发给开发者（经过相册的服务器发到发布中心，带上用户名、版本和这台的编号）。
// 本机开发的版本不发，就不显示
export default function FeedbackCard() {
  const [on, setOn] = useState(false)
  const [text, setText] = useState('')
  const [sending, setSending] = useState(false)
  const [sent, setSent] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    void feedbackOn().then(setOn)
  }, [])
  if (!on) return null

  const send = async () => {
    setSending(true)
    setError('')
    try {
      await sendFeedback(text.trim())
      setText('')
      setSent(true)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setSending(false)
    }
  }

  return (
    <SettingsCard
      title={t('反馈问题')}
      description={t('遇到问题或有建议，写下来发给开发者。会附带你的用户名、相册版本，不会发送照片。')}
      footer={
        error ? (
          <span className="text-danger">{error}</span>
        ) : sent ? (
          <span className="flex items-center gap-1.5 text-ok">
            <CircleCheck className="size-4" strokeWidth={2} />
            {t('已发送，谢谢')}
          </span>
        ) : null
      }
      footerActions={
        <Button primary onClick={send} disabled={sending || !text.trim()}>
          {t('发送')}
        </Button>
      }
    >
      <textarea
        aria-label={t('反馈问题')}
        placeholder={t('哪里不对，或者希望怎么改')}
        rows={4}
        maxLength={4000}
        value={text}
        onChange={(e) => {
          setText(e.target.value)
          setSent(false)
        }}
        className={cx(inputClass, 'h-auto resize-y py-2 leading-relaxed')}
      />
    </SettingsCard>
  )
}
