/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { useCallback, useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Spinner } from '@/components/ui/spinner'
import { cn } from '@/lib/utils'

import {
  getVerificationChallenge,
  solveProofOfWork,
  type VerificationAnswer,
  type VerificationChallenge,
} from '../lib/human-verification'

/**
 * HumanVerification renders the self-hosted check for one scene. It fetches a
 * challenge on mount, renders the matching UI (image code, slider or proof of
 * work) and reports the answer once the user solved it. While the feature is
 * off the component renders nothing and reports "not required".
 */
export function HumanVerification(props: {
  scene: string
  /** Called with the solved answer, or null when it is not solved. */
  onChange: (answer: VerificationAnswer | null) => void
}) {
  const { t } = useTranslation()
  const [challenge, setChallenge] = useState<VerificationChallenge | null>(null)
  const [required, setRequired] = useState(false)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [text, setText] = useState('')
  const [sliderX, setSliderX] = useState(0)
  const [powNonce, setPowNonce] = useState('')
  const [solving, setSolving] = useState(false)
  const abortRef = useRef<AbortController | null>(null)

  const load = useCallback(async () => {
    setLoading(true)
    setError('')
    setText('')
    setSliderX(0)
    setPowNonce('')
    props.onChange(null)
    try {
      const result = await getVerificationChallenge(props.scene)
      setRequired(result.required)
      setChallenge(result.challenge)
    } catch {
      setError(t('Verification is temporarily unavailable, please try again'))
    } finally {
      setLoading(false)
    }
    // onChange is stable enough for this form; re-fetching on identity change
    // would loop because parents usually pass an inline callback.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [props.scene])

  useEffect(() => {
    void load()
    return () => abortRef.current?.abort()
  }, [load])

  // Report each mode's current answer so the form can gate its submit button.
  useEffect(() => {
    if (!challenge) return
    if (challenge.mode === 'image') {
      props.onChange(
        text.trim() ? { id: challenge.id, answer: text.trim() } : null
      )
      return
    }
    if (challenge.mode === 'slider') {
      props.onChange(
        sliderX > 0 ? { id: challenge.id, answer: String(sliderX) } : null
      )
      return
    }
    props.onChange(powNonce ? { id: challenge.id, answer: powNonce } : null)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [challenge, text, sliderX, powNonce])

  const solve = async () => {
    if (!challenge || challenge.mode !== 'pow') return
    setSolving(true)
    setError('')
    const controller = new AbortController()
    abortRef.current = controller
    try {
      const nonce = await solveProofOfWork(
        challenge.seed ?? '',
        challenge.difficulty ?? 6,
        controller.signal
      )
      setPowNonce(nonce)
    } catch (error) {
      const message = error instanceof Error ? error.message : ''
      setError(
        message === 'aborted'
          ? ''
          : t('Verification took too long, please try again')
      )
    } finally {
      setSolving(false)
    }
  }

  if (loading) {
    return (
      <div className='text-muted-foreground flex items-center gap-2 text-xs'>
        <Spinner className='size-3' />
        {t('Preparing verification…')}
      </div>
    )
  }
  if (!required) return null

  return (
    <div className='space-y-2'>
      <div className='flex items-center justify-between gap-2'>
        <span className='text-sm font-medium'>{t('Human check')}</span>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          className='h-6 px-1.5 text-xs'
          onClick={() => void load()}
        >
          {t('Refresh')}
        </Button>
      </div>

      {challenge?.mode === 'image' && (
        <div className='flex items-center gap-2'>
          {challenge.image && (
            <img
              src={challenge.image}
              alt={t('Verification code')}
              width={challenge.width}
              height={challenge.height}
              className='rounded border'
            />
          )}
          <Input
            value={text}
            onChange={(event) => setText(event.target.value)}
            placeholder={t('Enter the code')}
            aria-label={t('Verification code')}
            autoComplete='off'
            className='w-28'
            maxLength={8}
          />
        </div>
      )}

      {challenge?.mode === 'slider' && (
        <div className='space-y-2'>
          {challenge.image && (
            <img
              src={challenge.image}
              alt={t('Slide to the gap')}
              width={challenge.width}
              height={challenge.height}
              className='max-w-full rounded border'
            />
          )}
          <input
            type='range'
            min={0}
            max={challenge.width ?? 300}
            value={sliderX}
            aria-label={t('Slide to the gap')}
            onChange={(event) => setSliderX(Number(event.target.value))}
            className='w-full'
          />
          <div className='text-muted-foreground text-xs'>
            {t('Drag until the gap lines up, then sign in')}
          </div>
        </div>
      )}

      {challenge?.mode === 'pow' && (
        <div className='flex items-center gap-2'>
          <Button
            type='button'
            variant='outline'
            size='sm'
            disabled={solving || Boolean(powNonce)}
            onClick={() => void solve()}
          >
            {solving && <Spinner className='mr-1 size-3' />}
            {powNonce ? t('Verified') : t('Tap to verify')}
          </Button>
          {!powNonce && (
            <span className='text-muted-foreground text-xs'>
              {t('Takes about a second, no picture needed')}
            </span>
          )}
        </div>
      )}

      {error && <p className='text-destructive text-xs'>{error}</p>}
      <p className={cn('text-muted-foreground text-[11px]')}>
        {t('This check runs on this server and needs no third party.')}
      </p>
      <p className='text-muted-foreground/70 text-[11px]'>
        {t('性能和安全由Xiaolan提供')}
      </p>
      <p className='text-muted-foreground/70 text-[11px]'>
        {t('此页面由xiaolan提供安全支持 Powered By Xiaolan')}
      </p>
    </div>
  )
}
