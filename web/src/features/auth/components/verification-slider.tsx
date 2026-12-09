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
import { ChevronRight } from 'lucide-react'
import { useCallback, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'

import { cn } from '@/lib/utils'

/** The notch the server cut out of the picture, in picture pixels. */
const PIECE = 44

/**
 * VerificationSlider is the slider puzzle: the picture shows a square notch, the
 * track below carries a handle the user drags until it lines up. It reports the
 * handle position in picture pixels, which is what the server compares.
 *
 * A native range input was tried first, but it renders as a hairline that does
 * not read as something draggable, so the handle is drawn explicitly.
 */
export function VerificationSlider(props: {
  image: string
  width: number
  height: number
  onChange: (offset: number | null) => void
}) {
  const { t } = useTranslation()
  const trackRef = useRef<HTMLDivElement | null>(null)
  const [offset, setOffset] = useState(0)
  const [dragging, setDragging] = useState(false)

  const report = useCallback(
    (value: number) => {
      setOffset(value)
      props.onChange(value > 0 ? value : null)
    },
    [props]
  )

  /** Maps a client X coordinate onto picture pixels. */
  const offsetFromClientX = useCallback(
    (clientX: number) => {
      const track = trackRef.current
      if (!track) return 0
      const rect = track.getBoundingClientRect()
      if (rect.width <= 0) return 0
      const handleWidth = 32
      const travel = rect.width - handleWidth
      const ratio = (clientX - rect.left - handleWidth / 2) / travel
      const clamped = Math.min(1, Math.max(0, ratio))
      return Math.round(clamped * props.width)
    },
    [props.width]
  )

  const handlePointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    event.preventDefault()
    setDragging(true)
    // Older browsers and test environments have no pointer capture.
    if (typeof event.currentTarget.setPointerCapture === 'function') {
      try {
        event.currentTarget.setPointerCapture(event.pointerId)
      } catch {
        // Capture is an optimisation: dragging still works without it.
      }
    }
    report(offsetFromClientX(event.clientX))
  }

  const handlePointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    if (!dragging) return
    report(offsetFromClientX(event.clientX))
  }

  const handlePointerUp = (event: React.PointerEvent<HTMLDivElement>) => {
    if (!dragging) return
    setDragging(false)
    if (
      typeof event.currentTarget.hasPointerCapture === 'function' &&
      event.currentTarget.hasPointerCapture(event.pointerId)
    ) {
      event.currentTarget.releasePointerCapture(event.pointerId)
    }
  }

  const handleKeyDown = (event: React.KeyboardEvent<HTMLDivElement>) => {
    const step = event.shiftKey ? 10 : 1
    if (event.key === 'ArrowLeft') {
      event.preventDefault()
      report(Math.max(0, offset - step))
    } else if (event.key === 'ArrowRight') {
      event.preventDefault()
      report(Math.min(props.width, offset + step))
    } else if (event.key === 'Home') {
      event.preventDefault()
      report(0)
    } else if (event.key === 'End') {
      event.preventDefault()
      report(props.width)
    }
  }

  const handleCenter = props.width > 0 ? (offset / props.width) * 100 : 0

  return (
    <div className='space-y-2'>
      <div className='relative inline-block max-w-full'>
        <img
          src={props.image}
          alt={t('Slide to the gap')}
          width={props.width}
          height={props.height}
          draggable={false}
          className='block max-w-full rounded border select-none'
        />
        {/* Where the piece would land, so the user sees the alignment. */}
        <div
          aria-hidden='true'
          className='border-primary pointer-events-none absolute rounded-sm border-2 shadow-[0_0_0_9999px_rgba(0,0,0,0.18)]'
          style={{
            // Percentages keep the marker aligned when the picture is scaled
            // down on a narrow screen.
            width: `${(PIECE / props.width) * 100}%`,
            height: `${(PIECE / props.height) * 100}%`,
            left: `${(offset / props.width) * 100}%`,
            top: `${((props.height / 2 - PIECE / 2) / props.height) * 100}%`,
          }}
        />
      </div>

      <div
        ref={trackRef}
        role='slider'
        tabIndex={0}
        aria-label={t('Slide to the gap')}
        aria-valuemin={0}
        aria-valuemax={props.width}
        aria-valuenow={offset}
        onPointerDown={handlePointerDown}
        onPointerMove={handlePointerMove}
        onPointerUp={handlePointerUp}
        onPointerCancel={handlePointerUp}
        onKeyDown={handleKeyDown}
        className={cn(
          'relative h-9 w-full touch-none rounded-full border bg-muted select-none',
          dragging && 'ring-primary/40 ring-2'
        )}
      >
        <div
          aria-hidden='true'
          className='bg-primary/25 absolute inset-y-0 left-0 rounded-l-full'
          style={{ width: `${handleCenter}%` }}
        />
        <div
          aria-hidden='true'
          className={cn(
            'bg-primary text-primary-foreground absolute top-1/2 flex size-8 -translate-y-1/2 cursor-grab items-center justify-center rounded-full shadow',
            dragging && 'cursor-grabbing'
          )}
          style={{ left: `${handleCenter}%` }}
        >
          <ChevronRight className='size-4' aria-hidden='true' />
        </div>
        {offset === 0 && (
          <span className='text-muted-foreground pointer-events-none absolute inset-0 flex items-center justify-center pl-6 text-xs'>
            {t('Drag the slider to the gap')}
          </span>
        )}
      </div>
    </div>
  )
}
