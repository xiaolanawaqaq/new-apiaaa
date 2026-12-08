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
import {
  CheckmarkCircle02Icon,
  RefreshIcon,
  Shield01Icon,
} from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge, type StatusVariant } from '@/components/status-badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { formatNumber, formatTimestampToDate } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  getChannelVerifySettings,
  getChannelVerifySummary,
  startChannelVerifyRun,
  updateChannelVerifySettings,
} from '../../api'
import type { ChannelVerifyRecord, ChannelVerifySettings } from '../../types'

/** The result classes the verifier stores, with the console label and tone. */
const RESULT_META: Record<
  string,
  { labelKey: string; variant: StatusVariant }
> = {
  ok: { labelKey: 'Key works', variant: 'success' },
  invalid_key: { labelKey: 'Key rejected', variant: 'danger' },
  forbidden: { labelKey: 'Plan rejected', variant: 'warning' },
  quota: { labelKey: 'Quota or rate limit', variant: 'warning' },
  model_missing: { labelKey: 'Probe model unavailable', variant: 'neutral' },
  upstream_error: { labelKey: 'Upstream error', variant: 'danger' },
  timeout: { labelKey: 'Timed out', variant: 'neutral' },
  unsupported: { labelKey: 'Not verifiable', variant: 'neutral' },
  error: { labelKey: 'Verification failed', variant: 'danger' },
}

function resultMeta(result: string) {
  return RESULT_META[result] ?? RESULT_META.error
}

/**
 * ChannelVerifyDialog shows the newest key-verification result of every
 * channel and lets an administrator start a run. A run sends a real request
 * with each channel's own key, so the outcome is what the upstream answered.
 */
export function ChannelVerifyDialog(props: {
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [onlyBroken, setOnlyBroken] = useState(false)

  const summaryQuery = useQuery({
    queryKey: ['channel-verify-summary'],
    queryFn: async () => requireServerSuccess(await getChannelVerifySummary()),
    enabled: props.open,
    meta: { errorToast: false },
  })
  const settingsQuery = useQuery({
    queryKey: ['channel-verify-settings'],
    queryFn: async () => requireServerSuccess(await getChannelVerifySettings()),
    enabled: props.open,
    meta: { errorToast: false },
  })

  const runMutation = useMutation({
    mutationFn: startChannelVerifyRun,
    onSuccess: (data) => {
      toast.success(
        t('Verifying {{count}} channels, results appear as they finish', {
          count: data.total,
        })
      )
      // The run finishes in the background; refresh shortly after so the table
      // fills in without the operator pressing anything.
      setTimeout(() => {
        void queryClient.invalidateQueries({ queryKey: ['channel-verify'] })
      }, 4000)
    },
    onError: (error) =>
      handleServerError(error, t('Failed to start verification')),
  })

  const settingsMutation = useMutation({
    mutationFn: updateChannelVerifySettings,
    onSuccess: () => {
      toast.success(t('Settings saved'))
      void queryClient.invalidateQueries({
        queryKey: ['channel-verify-settings'],
      })
    },
    onError: (error) => handleServerError(error, t('Failed to save settings')),
  })

  const items = summaryQuery.data?.data?.items ?? []
  const counts = summaryQuery.data?.data?.counts ?? {}
  const settings = settingsQuery.data
  const visible = onlyBroken
    ? items.filter((item) => item.result !== 'ok')
    : items
  const working = counts.ok ?? 0

  return (
    <Dialog
      open={props.open}
      onOpenChange={props.onOpenChange}
      title={t('Channel key verification')}
      description={t(
        'Each channel is tested with its own key against the real upstream. Only a rejected key can disable a channel.'
      )}
      contentClassName='sm:max-w-5xl'
      contentHeight='min(82dvh, 780px)'
    >
      <div className='flex min-h-0 flex-col gap-4'>
        <div className='flex flex-wrap items-center gap-3'>
          <div className='text-sm'>
            <span className='font-semibold'>{formatNumber(working)}</span>
            <span className='text-muted-foreground'>
              {' '}
              {t('of {{total}} channels pass', { total: items.length })}
            </span>
          </div>
          <div className='ml-auto flex items-center gap-2'>
            <Button
              variant='outline'
              size='sm'
              disabled={summaryQuery.isFetching}
              onClick={() => void summaryQuery.refetch()}
            >
              <HugeiconsIcon icon={RefreshIcon} className='size-4' />
              {t('Refresh')}
            </Button>
            <Button
              size='sm'
              disabled={runMutation.isPending || settings?.running}
              onClick={() => runMutation.mutate()}
            >
              <HugeiconsIcon icon={Shield01Icon} className='size-4' />
              {settings?.running ? t('Verifying…') : t('Verify all channels')}
            </Button>
          </div>
        </div>

        {settings && (
          <VerifySettings
            settings={settings}
            saving={settingsMutation.isPending}
            onSave={(input) => settingsMutation.mutate(input)}
          />
        )}

        <div className='flex items-center gap-2'>
          <Switch
            id='channel-verify-only-broken'
            checked={onlyBroken}
            onCheckedChange={setOnlyBroken}
          />
          <Label htmlFor='channel-verify-only-broken' className='text-sm'>
            {t('Show only failures')}
          </Label>
        </div>

        <div className='min-h-0 flex-1 overflow-auto rounded-md border'>
          {summaryQuery.isLoading && <LoadingState className='min-h-32' />}
          {summaryQuery.isError && (
            <ErrorState
              className='min-h-0'
              title={t('Failed to load verification results')}
              onRetry={() => void summaryQuery.refetch()}
            />
          )}
          {!summaryQuery.isLoading && visible.length === 0 && (
            <EmptyState
              className='min-h-32'
              title={
                items.length === 0
                  ? t('No verification yet')
                  : t('Every channel passes')
              }
              description={
                items.length === 0
                  ? t(
                      'Run a verification to test every channel with its own key.'
                    )
                  : undefined
              }
            />
          )}
          {visible.length > 0 && (
            <table className='w-full text-sm'>
              <thead className='bg-muted/40 sticky top-0 text-left'>
                <tr>
                  <th className='px-3 py-2 font-medium'>{t('Channel')}</th>
                  <th className='px-3 py-2 font-medium'>{t('Result')}</th>
                  <th className='px-3 py-2 font-medium'>{t('Model')}</th>
                  <th className='px-3 py-2 font-medium'>{t('Detail')}</th>
                  <th className='px-3 py-2 font-medium'>{t('Checked at')}</th>
                </tr>
              </thead>
              <tbody>
                {visible.map((item) => (
                  <VerifyRow key={item.id} item={item} />
                ))}
              </tbody>
            </table>
          )}
        </div>
      </div>
    </Dialog>
  )
}

function VerifyRow(props: { item: ChannelVerifyRecord }) {
  const { t } = useTranslation()
  const meta = resultMeta(props.item.result)
  return (
    <tr className='border-t'>
      <td className='max-w-[220px] px-3 py-2'>
        <div className='truncate font-medium'>{props.item.channel_name}</div>
        <div className='text-muted-foreground text-xs'>
          #{props.item.channel_id}
          {props.item.disabled && (
            <span className='text-destructive'> · {t('disabled now')}</span>
          )}
        </div>
      </td>
      <td className='px-3 py-2'>
        <StatusBadge
          label={t(meta.labelKey)}
          variant={meta.variant}
          copyable={false}
        />
      </td>
      <td className='text-muted-foreground max-w-[180px] truncate px-3 py-2 font-mono text-xs'>
        {props.item.model_name || '—'}
      </td>
      <td className='text-muted-foreground max-w-[260px] px-3 py-2 text-xs'>
        <span className='line-clamp-2 break-words'>{props.item.message}</span>
      </td>
      <td className='text-muted-foreground px-3 py-2 text-xs whitespace-nowrap'>
        {formatTimestampToDate(props.item.created_at)}
      </td>
    </tr>
  )
}

function VerifySettings(props: {
  settings: ChannelVerifySettings
  saving: boolean
  onSave: (input: {
    enabled: boolean
    auto_disable: boolean
    interval_hours: string
    concurrency: string
  }) => void
}) {
  const { t } = useTranslation()
  const [enabled, setEnabled] = useState(props.settings.enabled)
  const [autoDisable, setAutoDisable] = useState(props.settings.auto_disable)
  const [hours, setHours] = useState(String(props.settings.interval_hours))
  const [workers, setWorkers] = useState(String(props.settings.concurrency))

  return (
    <div className='bg-muted/30 grid gap-3 rounded-md border p-3 sm:grid-cols-2 lg:grid-cols-4'>
      <div className='flex items-center justify-between gap-2'>
        <div className='min-w-0'>
          <div className='text-sm font-medium'>
            {t('Scheduled verification')}
          </div>
          <div className='text-muted-foreground text-xs'>
            {t('Test every channel on a timer')}
          </div>
        </div>
        <Switch checked={enabled} onCheckedChange={setEnabled} />
      </div>
      <div className='flex items-center justify-between gap-2'>
        <div className='min-w-0'>
          <div className='text-sm font-medium'>
            {t('Disable rejected keys')}
          </div>
          <div className='text-muted-foreground text-xs'>
            {t('Only a 401 from the upstream disables')}
          </div>
        </div>
        <Switch checked={autoDisable} onCheckedChange={setAutoDisable} />
      </div>
      <div className='space-y-1'>
        <Label htmlFor='verify-interval' className='text-sm'>
          {t('Interval (hours)')}
        </Label>
        <Input
          id='verify-interval'
          type='number'
          min='1'
          max='720'
          value={hours}
          onChange={(event) => setHours(event.target.value)}
        />
      </div>
      <div className='space-y-1'>
        <Label htmlFor='verify-workers' className='text-sm'>
          {t('Concurrency')}
        </Label>
        <div className='flex gap-2'>
          <Input
            id='verify-workers'
            type='number'
            min='1'
            max='16'
            value={workers}
            onChange={(event) => setWorkers(event.target.value)}
          />
          <Button
            variant='outline'
            size='sm'
            disabled={props.saving}
            onClick={() =>
              props.onSave({
                enabled,
                auto_disable: autoDisable,
                interval_hours: hours,
                concurrency: workers,
              })
            }
          >
            <HugeiconsIcon icon={CheckmarkCircle02Icon} className='size-4' />
            {t('Save')}
          </Button>
        </div>
      </div>
    </div>
  )
}
