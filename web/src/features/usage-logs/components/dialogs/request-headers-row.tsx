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
import { ChevronDownIcon } from 'lucide-react'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'

/**
 * RequestHeadersRow lists the captured request headers of one relay request,
 * collapsed by default so the details dialog stays readable.
 */
export function RequestHeadersRow(props: { headers: Record<string, string> }) {
  const { t } = useTranslation()
  const [open, setOpen] = useState(false)
  const names = Object.keys(props.headers)
  if (names.length === 0) return null

  return (
    <div className='w-full'>
      <Button
        variant='ghost'
        size='sm'
        className='h-6 px-1.5 text-xs'
        aria-expanded={open}
        onClick={() => setOpen((current) => !current)}
      >
        {t('Request headers ({{count}})', { count: names.length })}
        <ChevronDownIcon
          aria-hidden='true'
          className={cn('size-3 transition-transform', open && 'rotate-180')}
        />
      </Button>
      {open && (
        <dl className='mt-1 space-y-0.5'>
          {names.map((name) => (
            <div
              key={name}
              className='flex min-w-0 flex-col gap-0.5 sm:flex-row sm:gap-2'
            >
              <dt className='text-muted-foreground shrink-0 font-mono text-[11px]'>
                {name}
              </dt>
              <dd className='min-w-0 font-mono text-[11px] break-all'>
                {props.headers[name]}
              </dd>
            </div>
          ))}
        </dl>
      )}
    </div>
  )
}
