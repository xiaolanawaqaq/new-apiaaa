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
import { ChevronDown, RefreshCcw, Save } from 'lucide-react'
import { useEffect, useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { LoadingState } from '@/components/loading-state'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Separator } from '@/components/ui/separator'
import { invalidateModelPricing } from '@/features/model-pricing/api'
import { formatTimestampToDate } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import {
  createServerError,
  requireServerSuccess,
} from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import { getUpstreamChannels, runPricingAutoSync } from '../api'
import { SettingsSection } from '../components/settings-section'
import { SettingsSwitchField } from '../components/settings-form-layout'
import { getOptionValue, useSystemOptions } from '../hooks/use-system-options'
import { useUpdateOption } from '../hooks/use-update-option'
import type {
  PricingAutoSyncResult,
  PricingAutoSyncSourceError,
  UpstreamChannel,
} from '../types'
import { ChannelSelectorDialog } from './channel-selector-dialog'

const MIN_INTERVAL_HOURS = 1
const MAX_INTERVAL_HOURS = 168

const AUTO_SYNC_OPTION_DEFAULTS = {
  PricingAutoSyncEnabled: false,
  PricingAutoSyncIntervalHours: 24,
  PricingAutoSyncChannelIDs: [] as number[],
  PricingAutoSyncIncludePresets: true,
  PricingAutoSyncAddModels: false,
  PricingAutoSyncLastRun: 0,
  PricingAutoSyncLastResult: '',
}

function isStringArray(value: unknown): value is string[] {
  return (
    Array.isArray(value) && value.every((item) => typeof item === 'string')
  )
}

function normalizeSourceErrors(value: unknown): PricingAutoSyncSourceError[] {
  if (!Array.isArray(value)) return []
  const errors: PricingAutoSyncSourceError[] = []
  for (const item of value) {
    if (typeof item === 'string') {
      errors.push({ source: item, error: '' })
      continue
    }
    if (!item || typeof item !== 'object') continue
    const record = item as Record<string, unknown>
    const source = typeof record.source === 'string' ? record.source : ''
    const error = typeof record.error === 'string' ? record.error : ''
    if (source || error) errors.push({ source, error })
  }
  return errors
}

/**
 * Parses the read-only `PricingAutoSyncLastResult` option written by the
 * backend. A malformed or stale value must never break the settings page, so
 * any parse failure simply hides the summary.
 */
function parseAutoSyncResult(raw: string): PricingAutoSyncResult | null {
  if (!raw) return null
  try {
    const parsed = JSON.parse(raw) as unknown
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
      return null
    }
    const record = parsed as Record<string, unknown>
    return {
      ran_at: Number(record.ran_at) || 0,
      applied: Number(record.applied) || 0,
      unchanged: Number(record.unchanged) || 0,
      created_models: isStringArray(record.created_models)
        ? record.created_models
        : [],
      errors: normalizeSourceErrors(record.errors),
      sources: isStringArray(record.sources) ? record.sources : [],
    }
  } catch {
    return null
  }
}

function sameChannelIds(a: number[], b: number[]) {
  if (a.length !== b.length) return false
  const left = [...a].sort((x, y) => x - y)
  const right = [...b].sort((x, y) => x - y)
  return left.every((id, index) => id === right[index])
}

type AutoSyncUpdate = {
  key: string
  value: string | boolean | number
}

/**
 * Settings card that drives the backend's scheduled upstream price sync.
 * The configuration lives in generic system options, so this card reads and
 * writes them directly instead of going through the page-level settings form.
 */
export function PricingAutoSyncCard() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const updateOption = useUpdateOption()
  const intervalInputId = useId()
  const intervalErrorId = useId()
  const [channelDialogOpen, setChannelDialogOpen] = useState(false)
  const [showErrors, setShowErrors] = useState(false)
  const [runError, setRunError] = useState<string | null>(null)

  const { data: optionsData, isLoading } = useSystemOptions()
  const saved = useMemo(() => {
    const values = getOptionValue(
      optionsData?.data,
      AUTO_SYNC_OPTION_DEFAULTS
    )
    return {
      enabled: values.PricingAutoSyncEnabled,
      intervalHours: String(values.PricingAutoSyncIntervalHours),
      channelIds: values.PricingAutoSyncChannelIDs,
      includePresets: values.PricingAutoSyncIncludePresets,
      addModels: values.PricingAutoSyncAddModels,
      lastRun: values.PricingAutoSyncLastRun,
      lastResult: parseAutoSyncResult(values.PricingAutoSyncLastResult),
    }
  }, [optionsData?.data])

  const [enabled, setEnabled] = useState(saved.enabled)
  const [intervalHours, setIntervalHours] = useState(saved.intervalHours)
  const [channelIds, setChannelIds] = useState<number[]>(saved.channelIds)
  const [includePresets, setIncludePresets] = useState(saved.includePresets)
  const [addModels, setAddModels] = useState(saved.addModels)

  useEffect(() => {
    setEnabled(saved.enabled)
    setIntervalHours(saved.intervalHours)
    setChannelIds(saved.channelIds)
    setIncludePresets(saved.includePresets)
    setAddModels(saved.addModels)
  }, [saved])

  const trimmedInterval = intervalHours.trim()
  const intervalNumber = Number(trimmedInterval)
  const intervalValid =
    /^\d+$/.test(trimmedInterval) &&
    intervalNumber >= MIN_INTERVAL_HOURS &&
    intervalNumber <= MAX_INTERVAL_HOURS

  const changes = useMemo<AutoSyncUpdate[]>(() => {
    const updates: AutoSyncUpdate[] = []
    if (enabled !== saved.enabled) {
      updates.push({ key: 'PricingAutoSyncEnabled', value: enabled })
    }
    if (intervalValid && String(intervalNumber) !== saved.intervalHours) {
      updates.push({
        key: 'PricingAutoSyncIntervalHours',
        value: String(intervalNumber),
      })
    }
    if (!sameChannelIds(channelIds, saved.channelIds)) {
      updates.push({
        key: 'PricingAutoSyncChannelIDs',
        value: JSON.stringify([...channelIds].sort((a, b) => a - b)),
      })
    }
    if (includePresets !== saved.includePresets) {
      updates.push({
        key: 'PricingAutoSyncIncludePresets',
        value: includePresets,
      })
    }
    if (addModels !== saved.addModels) {
      updates.push({ key: 'PricingAutoSyncAddModels', value: addModels })
    }
    return updates
  }, [
    addModels,
    channelIds,
    enabled,
    includePresets,
    intervalNumber,
    intervalValid,
    saved,
  ])

  const saveChanges = async () => {
    if (!intervalValid) return false
    try {
      for (const update of changes) {
        await updateOption.mutateAsync(update)
      }
      return true
    } catch {
      // `useUpdateOption` already reports the failure to the user.
      return false
    }
  }

  const runMutation = useMutation({
    mutationFn: async () => {
      const response = await runPricingAutoSync({})
      if (!response.success || !response.data) {
        throw createServerError(
          response,
          t('Failed to run automatic sync')
        )
      }
      return response.data
    },
    onSuccess: async () => {
      setRunError(null)
      toast.success(t('Prices synced successfully'))
      await invalidateModelPricing(queryClient)
    },
    onError: (error: Error) => {
      setRunError(error.message)
      handleServerError(error, t('Failed to run automatic sync'))
    },
  })

  const handleRunNow = async () => {
    if (!intervalValid) return
    setRunError(null)
    if (changes.length) {
      const savedOk = await saveChanges()
      if (!savedOk) return
    }
    runMutation.mutate()
  }

  const { data: channelsData, isLoading: channelsLoading } = useQuery({
    queryKey: ['upstream-channels'],
    queryFn: async () => requireServerSuccess(await getUpstreamChannels()),
    enabled: channelDialogOpen,
  })
  const channels = useMemo<UpstreamChannel[]>(
    () => (channelsData?.data ?? []).filter((channel) => channel.id > 0),
    [channelsData?.data]
  )

  const lastRunText = saved.lastRun
    ? formatTimestampToDate(saved.lastRun)
    : t('Never')
  const lastResult = saved.lastResult
  const isSyncing = runMutation.isPending
  const isSaving = updateOption.isPending

  if (isLoading) {
    return (
      <SettingsSection title={t('Automatic upstream price sync')}>
        <LoadingState />
      </SettingsSection>
    )
  }

  return (
    <SettingsSection title={t('Automatic upstream price sync')}>
      <div className='flex max-w-3xl flex-col gap-1'>
        <SettingsSwitchField
          controlId='pricing-auto-sync-enabled'
          checked={enabled}
          onCheckedChange={setEnabled}
          label={t('Enable scheduled sync')}
          description={t(
            'Automatically sync upstream prices at a fixed interval.'
          )}
        />

        {enabled && (
          <div className='flex flex-col gap-2 py-2.5'>
            <Label htmlFor={intervalInputId}>
              {t('Sync interval (hours)')}
            </Label>
            <Input
              id={intervalInputId}
              type='number'
              inputMode='numeric'
              min={MIN_INTERVAL_HOURS}
              max={MAX_INTERVAL_HOURS}
              step={1}
              value={intervalHours}
              onChange={(event) => setIntervalHours(event.target.value)}
              className='w-36 tabular-nums'
              aria-invalid={!intervalValid}
              aria-describedby={!intervalValid ? intervalErrorId : undefined}
            />
            <p
              id={intervalErrorId}
              className={cn(
                'text-xs',
                intervalValid ? 'text-muted-foreground' : 'text-destructive'
              )}
            >
              {intervalValid
                ? t('How often the automatic sync runs.')
                : t(
                    'Sync interval must be a whole number between 1 and 168 hours.'
                  )}
            </p>
          </div>
        )}

        <div className='flex flex-col gap-2 py-2.5'>
          <Label>{t('Channels')}</Label>
          <div className='flex flex-wrap items-center gap-2'>
            <Button
              type='button'
              variant='outline'
              size='sm'
              onClick={() => setChannelDialogOpen(true)}
            >
              {t('Select channels')}
            </Button>
            <span className='text-muted-foreground text-xs'>
              {channelIds.length
                ? t('Selected channel IDs: {{ids}}', {
                    ids: [...channelIds].sort((a, b) => a - b).join(', '),
                  })
                : t('All enabled channels')}
            </span>
          </div>
        </div>

        <SettingsSwitchField
          controlId='pricing-auto-sync-presets'
          checked={includePresets}
          onCheckedChange={setIncludePresets}
          label={t('Use built-in presets as fallback')}
          description={t(
            'Fill missing prices from models.dev and the official presets.'
          )}
        />
        <SettingsSwitchField
          controlId='pricing-auto-sync-add-models'
          checked={addModels}
          onCheckedChange={setAddModels}
          label={t('Add new upstream models automatically')}
          description={t(
            'Create model library entries for upstream models that do not exist locally.'
          )}
        />

        <Separator className='my-2' />

        <div className='flex flex-col gap-4'>
          <div className='flex flex-wrap items-center justify-between gap-3'>
            <div className='min-w-0 space-y-1'>
              <div className='text-sm font-medium'>
                {t('Last run')}: {lastRunText}
              </div>
              {lastResult ? (
                <div className='text-muted-foreground flex flex-wrap items-center gap-x-3 gap-y-1 text-xs'>
                  <span>
                    {t('{{count}} prices applied', {
                      count: lastResult.applied,
                    })}
                  </span>
                  <span>
                    {t('{{count}} unchanged', {
                      count: lastResult.unchanged,
                    })}
                  </span>
                  <span>
                    {t('{{count}} models created', {
                      count: lastResult.created_models.length,
                    })}
                  </span>
                  {lastResult.errors.length > 0 && (
                    <Button
                      type='button'
                      variant='ghost'
                      size='sm'
                      className='h-6 px-2 text-xs'
                      aria-expanded={showErrors}
                      onClick={() => setShowErrors((previous) => !previous)}
                    >
                      {t('Failed sources ({{count}})', {
                        count: lastResult.errors.length,
                      })}
                      <ChevronDown
                        className={cn(
                          'size-3 transition-transform',
                          showErrors && 'rotate-180'
                        )}
                        aria-hidden
                      />
                    </Button>
                  )}
                </div>
              ) : (
                <div className='text-muted-foreground text-xs'>
                  {t('No sync has run yet.')}
                </div>
              )}
            </div>
            <div className='flex flex-wrap items-center gap-2'>
              <Button
                type='button'
                variant='outline'
                onClick={() => void saveChanges()}
                disabled={
                  isSaving ||
                  !changes.length ||
                  !intervalValid ||
                  isLoading
                }
              >
                <Save className='size-4' aria-hidden />
                {isSaving ? t('Saving...') : t('Save settings')}
              </Button>
              <Button
                type='button'
                onClick={() => void handleRunNow()}
                disabled={isSyncing || isSaving || !intervalValid}
              >
                <RefreshCcw
                  className={cn('size-4', isSyncing && 'animate-spin')}
                  aria-hidden
                />
                {isSyncing ? t('Syncing...') : t('Sync now')}
              </Button>
            </div>
          </div>

          {runError && (
            <Alert variant='destructive'>
              <AlertDescription>{runError}</AlertDescription>
            </Alert>
          )}

          {lastResult && showErrors && lastResult.errors.length > 0 && (
            <ul className='bg-muted/20 flex flex-col gap-1 rounded-lg border p-3 text-xs'>
              {lastResult.errors.map((item) => (
                <li
                  key={`${item.source}:${item.error}`}
                  className='min-w-0'
                >
                  <span className='font-medium break-all'>
                    {item.source || t('Unknown')}
                  </span>
                  <span className='text-muted-foreground break-all'>
                    {item.error ? `: ${item.error}` : ''}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </div>
      </div>

      <ChannelSelectorDialog
        open={channelDialogOpen}
        onOpenChange={setChannelDialogOpen}
        channels={channels}
        selectedChannelIds={channelIds}
        onSelectedChannelIdsChange={setChannelIds}
        channelEndpoints={{}}
        onChannelEndpointsChange={() => undefined}
        onConfirm={(selectedIds) => setChannelIds(selectedIds)}
        showEndpoint={false}
        emptyContent={
          channelsLoading
            ? t('Loading channels...')
            : t('No channels found')
        }
      />
    </SettingsSection>
  )
}
