import { useQuery } from '@tanstack/react-query'
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  Clock3,
  RefreshCw,
  XCircle,
} from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { StatusBadge } from '@/components/status-badge'
import { Button, buttonVariants } from '@/components/ui/button'
import {
  Collapsible,
  CollapsibleContent,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { IconBadge } from '@/components/ui/icon-badge'
import { TitledCard } from '@/components/ui/titled-card'
import { formatNumber } from '@/lib/format'
import { requireServerSuccess } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

import { getChannelHealth } from '../api'
import { CHANNEL_STATUS } from '../constants'

function formatLatency(value: number, unavailable: string) {
  return value > 0 ? `${formatNumber(value)} ms` : unavailable
}

export function ChannelHealthPanel() {
  const { t } = useTranslation()
  // Collapsed by default: the health summary is secondary, and an expanded
  // panel would leave the channel list too little height to scroll.
  const [open, setOpen] = useState(false)
  const query = useQuery({
    queryKey: ['channel-health'],
    queryFn: async () => requireServerSuccess(await getChannelHealth()),
    staleTime: 15_000,
    refetchInterval: 30_000,
  })

  const data = query.data?.data
  const counts = data?.counts
  const totalAttempts =
    data?.items.reduce((sum, item) => sum + item.dispatch.attempts, 0) ?? 0
  const totalSuccesses =
    data?.items.reduce((sum, item) => sum + item.dispatch.successes, 0) ?? 0
  const successRate =
    totalAttempts > 0 ? Math.round((totalSuccesses / totalAttempts) * 100) : 0
  const attention =
    data?.items.filter((item) => item.status !== CHANNEL_STATUS.ENABLED) ?? []
  const summary = data
    ? `${counts?.enabled ?? 0} ${t('Enabled')} · ${counts?.auto_disabled ?? 0} ${t('Auto Disabled')} · ${counts?.manual_disabled ?? 0} ${t('Manual Disabled')} · ${successRate}% ${t('Success rate')}`
    : t('Routing health and recent dispatch performance')

  return (
    <Collapsible open={open} onOpenChange={setOpen}>
      <TitledCard
        title={t('Channel health')}
        description={summary}
        icon={<Activity />}
        iconTone='info'
        disableHoverEffect
        action={
          <div className='flex items-center justify-end gap-1'>
            <Button
              variant='ghost'
              size='icon'
              onClick={() => void query.refetch()}
              aria-label={t('Refresh')}
            >
              <RefreshCw
                className={query.isFetching ? 'animate-spin' : undefined}
              />
            </Button>
            <CollapsibleTrigger
              aria-label={open ? t('Collapse') : t('Expand')}
              className={cn(
                buttonVariants({ variant: 'ghost', size: 'icon' }),
                'shrink-0'
              )}
            >
              <ChevronDown
                aria-hidden='true'
                className={cn('transition-transform', open && 'rotate-180')}
              />
            </CollapsibleTrigger>
          </div>
        }
      >
        <CollapsibleContent>
          {query.isPending && <LoadingState className='min-h-24' />}
          {query.isError && (
            <ErrorState
              className='min-h-0'
              title={t('Failed to load channel health')}
              onRetry={() => void query.refetch()}
            />
          )}
          {data && (
            <>
              <div className='grid grid-cols-2 gap-3 sm:grid-cols-4'>
                <Metric
                  icon={<CheckCircle2 />}
                  label={t('Enabled')}
                  value={counts?.enabled ?? 0}
                  tone='success'
                />
                <Metric
                  icon={<AlertTriangle />}
                  label={t('Auto Disabled')}
                  value={counts?.auto_disabled ?? 0}
                  tone='warning'
                />
                <Metric
                  icon={<XCircle />}
                  label={t('Manual Disabled')}
                  value={counts?.manual_disabled ?? 0}
                  tone='destructive'
                />
                <Metric
                  icon={<Clock3 />}
                  label={t('Success rate')}
                  value={`${successRate}%`}
                  tone='info'
                />
              </div>
              {attention.length > 0 && (
                <div className='mt-4 border-t pt-4'>
                  <div className='mb-2 text-sm font-medium'>
                    {t('Needs attention')}
                  </div>
                  <div className='grid gap-2 sm:grid-cols-2 lg:grid-cols-3'>
                    {attention.slice(0, 6).map((item) => (
                      <div
                        key={item.id}
                        className='bg-muted/30 flex min-w-0 items-center justify-between gap-3 rounded-lg px-3 py-2 text-sm'
                      >
                        <div className='min-w-0'>
                          <div className='truncate font-medium'>
                            {item.name}
                          </div>
                          <div className='text-muted-foreground truncate text-xs'>
                            {item.dispatch.attempts > 0
                              ? `${formatLatency(item.dispatch.ewma_latency_ms, t('No latency data'))} · ${item.dispatch.failures} ${t('failures')}`
                              : t('No recent dispatch data')}
                          </div>
                        </div>
                        <StatusBadge
                          label={
                            item.status === CHANNEL_STATUS.AUTO_DISABLED
                              ? t('Auto Disabled')
                              : t('Disabled')
                          }
                          variant={
                            item.status === CHANNEL_STATUS.AUTO_DISABLED
                              ? 'warning'
                              : 'danger'
                          }
                          copyable={false}
                        />
                      </div>
                    ))}
                  </div>
                </div>
              )}
            </>
          )}
        </CollapsibleContent>
      </TitledCard>
    </Collapsible>
  )
}

function Metric(props: {
  icon: ReactNode
  label: string
  value: ReactNode
  tone: 'success' | 'warning' | 'destructive' | 'info'
}) {
  return (
    <div className='bg-muted/30 flex items-center gap-2 rounded-lg px-3 py-2'>
      <IconBadge tone={props.tone} size='sm'>
        {props.icon}
      </IconBadge>
      <div className='min-w-0'>
        <div className='text-lg leading-tight font-semibold'>{props.value}</div>
        <div className='text-muted-foreground truncate text-xs'>
          {props.label}
        </div>
      </div>
    </div>
  )
}
