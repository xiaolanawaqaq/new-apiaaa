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
import { Delete02Icon, Image01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { ConfirmDialog } from '@/components/confirm-dialog'
import { Dialog } from '@/components/dialog'
import { EmptyState } from '@/components/empty-state'
import { ErrorState } from '@/components/error-state'
import { LoadingState } from '@/components/loading-state'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { formatBytes, formatTimestampToDate } from '@/lib/format'
import { handleServerError } from '@/lib/handle-server-error'
import { requireServerSuccess } from '@/lib/server-error-message'

import {
  deleteGeneratedImage,
  getGeneratedImages,
  getGeneratedImageStats,
} from '../../api'
import type { GeneratedImage, GeneratedImageFilters } from '../../types'
import { CompactDateTimeRangePicker } from '../compact-date-time-range-picker'

const PAGE_SIZE = 24

/** imageUrl points the browser at the stored file through the admin route. */
function imageUrl(image: GeneratedImage): string {
  return `/api/generated-images/${image.id}/file`
}

export function GeneratedImagesView(props: { isRoot: boolean }) {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [page, setPage] = useState(1)
  const [model, setModel] = useState('')
  const [username, setUsername] = useState('')
  const [range, setRange] = useState<{ start?: Date; end?: Date }>({})
  const [filters, setFilters] = useState<GeneratedImageFilters>({})
  const [preview, setPreview] = useState<GeneratedImage | null>(null)
  const [pendingDelete, setPendingDelete] = useState<GeneratedImage | null>(
    null
  )

  const query = useQuery({
    queryKey: ['generated-images', filters, page],
    queryFn: async () =>
      requireServerSuccess(
        await getGeneratedImages({ ...filters, p: page, page_size: PAGE_SIZE })
      ),
    gcTime: 0,
    meta: { errorToast: false },
  })
  const statsQuery = useQuery({
    queryKey: ['generated-images', 'stats'],
    queryFn: async () => requireServerSuccess(await getGeneratedImageStats()),
    meta: { errorToast: false },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: number) => deleteGeneratedImage(id),
    onSuccess: () => {
      toast.success(t('Image deleted'))
      setPendingDelete(null)
      void queryClient.invalidateQueries({ queryKey: ['generated-images'] })
    },
    onError: (error) => handleServerError(error, t('Failed to delete image')),
  })

  const data = query.data?.data
  const items: GeneratedImage[] = Array.isArray(data)
    ? data
    : ((data as { items?: GeneratedImage[] } | undefined)?.items ?? [])
  const total = Array.isArray(data)
    ? items.length
    : ((data as { total?: number } | undefined)?.total ?? 0)
  const totalPages = Math.max(1, Math.ceil(total / PAGE_SIZE))
  const stats = statsQuery.data?.data
  const invalidRange = !!(range.start && range.end && range.end < range.start)

  const applyFilters = () => {
    if (invalidRange) return
    setPage(1)
    setFilters({
      model_name: model.trim() || undefined,
      username: username.trim() || undefined,
      start_timestamp: range.start
        ? Math.floor(range.start.getTime() / 1000)
        : undefined,
      end_timestamp: range.end
        ? Math.floor(range.end.getTime() / 1000)
        : undefined,
    })
  }

  return (
    <div className='min-w-0 space-y-4'>
      <div className='flex flex-wrap items-center justify-between gap-3'>
        <div className='min-w-0'>
          <h3 className='font-medium'>{t('Generated Images')}</h3>
          <p className='text-muted-foreground text-xs'>
            {t('{{count}} images, {{size}} on disk', {
              count: stats?.total ?? total,
              size: formatBytes(stats?.total_bytes ?? 0),
            })}
          </p>
        </div>
        <Button
          variant='outline'
          size='sm'
          disabled={query.isFetching}
          onClick={() => void query.refetch()}
        >
          {t('Refresh')}
        </Button>
      </div>

      <form
        className='flex flex-wrap items-center gap-2'
        onSubmit={(event) => {
          event.preventDefault()
          applyFilters()
        }}
      >
        <Input
          className='w-48'
          aria-label={t('Model')}
          placeholder={t('Model')}
          value={model}
          onChange={(event) => setModel(event.target.value)}
        />
        <Input
          className='w-40'
          aria-label={t('Username')}
          placeholder={t('Username')}
          value={username}
          onChange={(event) => setUsername(event.target.value)}
        />
        <CompactDateTimeRangePicker
          start={range.start}
          end={range.end}
          onChange={setRange}
        />
        <Button
          type='submit'
          variant='outline'
          size='sm'
          disabled={invalidRange}
        >
          {t('Search')}
        </Button>
        <Button
          type='button'
          variant='ghost'
          size='sm'
          onClick={() => {
            setModel('')
            setUsername('')
            setRange({})
            setFilters({})
            setPage(1)
          }}
        >
          {t('Reset')}
        </Button>
      </form>

      {query.isLoading && <LoadingState />}
      {query.isError && (
        <ErrorState
          title={t('Failed to load generated images')}
          onRetry={() => void query.refetch()}
        />
      )}
      {!query.isLoading && !query.isError && items.length === 0 && (
        <EmptyState
          title={t('No generated images yet')}
          description={t(
            'Images appear here after a user calls an image model, when the response carries the image or its link.'
          )}
        />
      )}

      {items.length > 0 && (
        <div className='grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4'>
          {items.map((image) => (
            <figure
              key={image.id}
              className='bg-muted/40 group relative overflow-hidden rounded-md border'
            >
              <button
                type='button'
                className='block aspect-square w-full'
                onClick={() => setPreview(image)}
                aria-label={t('View image')}
              >
                {image.source_url ? (
                  <img
                    src={image.source_url}
                    alt={image.prompt || t('Generated image')}
                    className='size-full object-cover'
                    loading='lazy'
                    referrerPolicy='no-referrer'
                  />
                ) : (
                  <img
                    src={imageUrl(image)}
                    alt={image.prompt || t('Generated image')}
                    className='size-full object-cover'
                    loading='lazy'
                  />
                )}
              </button>
              <figcaption className='space-y-0.5 p-2 text-[11px] leading-tight'>
                <div className='flex items-center justify-between gap-1'>
                  <span className='truncate font-medium'>{image.username}</span>
                  <span className='text-muted-foreground shrink-0'>
                    {formatTimestampToDate(image.created_at)}
                  </span>
                </div>
                <div className='text-muted-foreground truncate'>
                  {image.model_name}
                </div>
              </figcaption>
              {props.isRoot && (
                <Button
                  variant='secondary'
                  size='icon'
                  className='absolute top-1 right-1 size-7 opacity-0 transition group-hover:opacity-100 focus-visible:opacity-100'
                  aria-label={t('Delete image')}
                  onClick={() => setPendingDelete(image)}
                >
                  <HugeiconsIcon icon={Delete02Icon} className='size-4' />
                </Button>
              )}
            </figure>
          ))}
        </div>
      )}

      {totalPages > 1 && (
        <div className='flex items-center justify-end gap-2'>
          <Button
            variant='outline'
            size='sm'
            disabled={page <= 1}
            onClick={() => setPage((current) => Math.max(1, current - 1))}
          >
            {t('Previous')}
          </Button>
          <span className='text-muted-foreground text-xs'>
            {page} / {totalPages}
          </span>
          <Button
            variant='outline'
            size='sm'
            disabled={page >= totalPages}
            onClick={() =>
              setPage((current) => Math.min(totalPages, current + 1))
            }
          >
            {t('Next')}
          </Button>
        </div>
      )}

      <Dialog
        open={preview !== null}
        onOpenChange={(open) => {
          if (!open) setPreview(null)
        }}
        title={preview?.prompt || t('Generated image')}
        description={
          preview
            ? `${preview.username} · ${preview.model_name} · ${formatTimestampToDate(preview.created_at)}`
            : undefined
        }
        contentClassName='sm:max-w-3xl'
      >
        {preview && (
          <div className='space-y-3'>
            <img
              src={preview.source_url || imageUrl(preview)}
              alt={preview.prompt || t('Generated image')}
              className='mx-auto max-h-[60dvh] rounded-md object-contain'
              referrerPolicy='no-referrer'
            />
            <div className='text-muted-foreground flex flex-wrap items-center gap-3 text-xs'>
              <span className='inline-flex items-center gap-1'>
                <HugeiconsIcon icon={Image01Icon} className='size-3.5' />
                {preview.size_bytes > 0
                  ? formatBytes(preview.size_bytes)
                  : t('Link only')}
              </span>
              <span>#{preview.request_id || preview.id}</span>
              {preview.source_url && (
                <a
                  className='underline'
                  href={preview.source_url}
                  target='_blank'
                  rel='noreferrer'
                >
                  {t('Open original')}
                </a>
              )}
            </div>
          </div>
        )}
      </Dialog>

      <ConfirmDialog
        open={pendingDelete !== null}
        onOpenChange={(open) => {
          if (!open) setPendingDelete(null)
        }}
        title={t('Delete image')}
        desc={t(
          'This removes the record and the stored file. It cannot be undone.'
        )}
        destructive
        isLoading={deleteMutation.isPending}
        handleConfirm={() => {
          if (pendingDelete) deleteMutation.mutate(pendingDelete.id)
        }}
      />
    </div>
  )
}
