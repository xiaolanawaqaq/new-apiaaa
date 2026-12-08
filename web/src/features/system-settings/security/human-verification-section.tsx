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
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Switch } from '@/components/ui/switch'
import { api } from '@/lib/api'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import { SettingsSection } from '../components/settings-section'

interface VerificationSettings {
  enabled: boolean
  mode: string
  scenes: string[]
  available_modes: string[]
  available_scenes: string[]
}

const MODE_LABELS: Record<string, string> = {
  image: 'Picture code',
  slider: 'Slider puzzle',
  pow: 'Proof of work',
}

const SCENE_LABELS: Record<string, string> = {
  login: 'Sign in',
  register: 'Registration',
  reset: 'Password reset',
  sensitive: 'Sensitive actions',
}

/**
 * HumanVerificationSection configures the self-hosted check. It talks to the
 * dedicated verification endpoints because the settings are a mode plus a scene
 * list, which the generic option form cannot express.
 */
export function HumanVerificationSection() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [mode, setMode] = useState('')
  const [scenes, setScenes] = useState<string[] | null>(null)
  const [enabled, setEnabled] = useState<boolean | null>(null)

  const query = useQuery({
    queryKey: ['verification-settings'],
    queryFn: async () => {
      const response = await api.get('/api/verification/settings')
      return requireServerSuccess(response.data).data as VerificationSettings
    },
    meta: { errorToast: false },
  })

  const save = useMutation({
    mutationFn: async () => {
      const response = await api.put('/api/verification/settings', {
        enabled: enabled ?? query.data?.enabled,
        mode: mode || query.data?.mode,
        scenes: scenes ?? query.data?.scenes,
      })
      return requireServerSuccess(response.data)
    },
    onSuccess: () => {
      toast.success(t('Saved'))
      setEnabled(null)
      setMode('')
      setScenes(null)
      void queryClient.invalidateQueries({
        queryKey: ['verification-settings'],
      })
    },
    onError: (error) => handleServerError(error, t('Failed to save')),
  })

  const settings = query.data
  const currentMode = mode || settings?.mode || 'image'
  const currentScenes = scenes ?? settings?.scenes ?? []
  const currentEnabled = enabled ?? settings?.enabled ?? false

  const toggleScene = (scene: string) => {
    const next = currentScenes.includes(scene)
      ? currentScenes.filter((item) => item !== scene)
      : [...currentScenes, scene]
    setScenes(next)
  }

  return (
    <SettingsSection title={t('Human verification')}>
      <div className='space-y-5'>
        <p className='text-muted-foreground text-sm'>
          {t(
            'Sign-in checks run on this server: a picture code, a slider puzzle or a proof of work. No Cloudflare or third-party CAPTCHA is involved.'
          )}
        </p>

        {query.isLoading && (
          <p className='text-muted-foreground text-sm'>{t('Loading…')}</p>
        )}

        {settings && (
          <>
            <div className='flex items-start justify-between gap-3'>
              <div className='min-w-0'>
                <Label className='text-sm'>
                  {t('Turn on human verification')}
                </Label>
                <p className='text-muted-foreground text-xs'>
                  {t('Off by default. Nothing changes until you enable it.')}
                </p>
              </div>
              <Switch
                checked={currentEnabled}
                onCheckedChange={setEnabled}
                aria-label={t('Turn on human verification')}
              />
            </div>

            <div className='space-y-2'>
              <Label className='text-sm'>{t('Challenge type')}</Label>
              <Select
                value={currentMode}
                onValueChange={(value) => setMode(value ?? '')}
              >
                <SelectTrigger className='w-56'>
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {settings.available_modes.map((item) => (
                    <SelectItem key={item} value={item}>
                      {t(MODE_LABELS[item] ?? item)}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>

            <div className='space-y-2'>
              <Label className='text-sm'>{t('Where to ask for it')}</Label>
              <div className='flex flex-wrap gap-4'>
                {settings.available_scenes.map((scene) => (
                  <label
                    key={scene}
                    className='flex items-center gap-2 text-sm'
                  >
                    <input
                      type='checkbox'
                      className='size-4'
                      checked={currentScenes.includes(scene)}
                      onChange={() => toggleScene(scene)}
                    />
                    {t(SCENE_LABELS[scene] ?? scene)}
                  </label>
                ))}
              </div>
              <p className='text-muted-foreground text-xs'>
                {t(
                  'API relay paths are never challenged: an API client cannot solve a picture, so they rely on rate limiting instead.'
                )}
              </p>
            </div>

            <Button
              size='sm'
              disabled={save.isPending}
              onClick={() => save.mutate()}
            >
              {t('Save')}
            </Button>
          </>
        )}
      </div>
    </SettingsSection>
  )
}
