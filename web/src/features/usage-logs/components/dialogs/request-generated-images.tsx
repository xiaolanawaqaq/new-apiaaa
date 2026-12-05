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
import { Image01Icon } from '@hugeicons/core-free-icons'
import { HugeiconsIcon } from '@hugeicons/react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'

import { requireServerSuccess } from '@/lib/server-error-message'

import { getRequestGeneratedImages } from '../../api'
import type { GeneratedImage } from '../../types'
import { DetailSection } from './log-detail-layout'

/**
 * RequestGeneratedImages shows the images one relay request produced. The
 * section is silent until the request turns out to have images, so a text
 * request's details stay unchanged.
 */
export function RequestGeneratedImages(props: { requestId: string }) {
  const { t } = useTranslation()
  const query = useQuery({
    queryKey: ['generated-images', 'by-request', props.requestId],
    queryFn: async () =>
      requireServerSuccess(await getRequestGeneratedImages(props.requestId)),
    enabled: Boolean(props.requestId),
    staleTime: 60_000,
    meta: { errorToast: false },
  })

  const data = query.data?.data
  const images: GeneratedImage[] = Array.isArray(data) ? data : []
  if (images.length === 0) return null

  return (
    <DetailSection
      icon={<HugeiconsIcon icon={Image01Icon} className='size-3.5' />}
      iconTone='chart-3'
      label={`${t('Generated Images')} (${images.length})`}
    >
      <div className='grid grid-cols-2 gap-2 sm:grid-cols-3'>
        {images.map((image) => (
          <a
            key={image.id}
            href={image.source_url || `/api/generated-images/${image.id}/file`}
            target='_blank'
            rel='noreferrer'
            className='bg-muted/40 block overflow-hidden rounded border'
          >
            <img
              src={image.source_url || `/api/generated-images/${image.id}/file`}
              alt={image.prompt || t('Generated image')}
              className='aspect-square w-full object-cover'
              loading='lazy'
              referrerPolicy='no-referrer'
            />
          </a>
        ))}
      </div>
    </DetailSection>
  )
}
