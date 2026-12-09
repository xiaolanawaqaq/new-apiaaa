import { fireEvent, render, screen } from '@testing-library/react'
import { createInstance } from 'i18next'
import { I18nextProvider } from 'react-i18next'
import { beforeAll, describe, expect, it, vi } from 'vitest'

import en from '@/i18n/locales/en.json'

import { VerificationSlider } from '../verification-slider'

let i18n: ReturnType<typeof createInstance>

beforeAll(async () => {
  i18n = createInstance()
  await i18n.init({
    lng: 'en',
    resources: { en },
    interpolation: { escapeValue: false },
  })
})

function renderSlider(onChange = vi.fn()) {
  const view = render(
    <I18nextProvider i18n={i18n}>
      <VerificationSlider
        image='data:image/png;base64,AAA'
        width={300}
        height={150}
        onChange={onChange}
      />
    </I18nextProvider>
  )
  return { view, onChange }
}

/** jsdom reports zero-size rects, so the track needs an explicit one. */
function stubTrack(width: number) {
  const slider = screen.getByRole('slider')
  slider.getBoundingClientRect = () =>
    ({ left: 0, top: 0, width, height: 36, right: width, bottom: 36, x: 0, y: 0, toJSON: () => ({}) }) as DOMRect
  return slider
}

describe('VerificationSlider', () => {
  it('shows a draggable handle instead of a bare range input', () => {
    renderSlider()
    expect(screen.getByRole('slider')).toBeVisible()
    expect(screen.getByText('Drag the slider to the gap')).toBeVisible()
  })

  it('reports the drag position in picture pixels', () => {
    const { onChange } = renderSlider()
    const slider = stubTrack(300)

    // Middle of the track: half the picture width, allowing for the handle.
    fireEvent.pointerDown(slider, { clientX: 150, pointerId: 1 })
    expect(onChange).toHaveBeenLastCalledWith(expect.any(Number))
    const reported = onChange.mock.calls.at(-1)?.[0] as number
    expect(reported).toBeGreaterThan(100)
    expect(reported).toBeLessThan(200)
  })

  it('reports nothing before the user moves the handle', () => {
    const { onChange } = renderSlider()
    expect(onChange).not.toHaveBeenCalledWith(1)
    // The initial state is unsolved, so the form stays blocked.
    expect(screen.getByRole('slider')).toHaveAttribute('aria-valuenow', '0')
  })

  it('moves with the keyboard so it can be used without a pointer', () => {
    const { onChange } = renderSlider()
    const slider = stubTrack(300)

    fireEvent.keyDown(slider, { key: 'ArrowRight' })
    expect(onChange).toHaveBeenLastCalledWith(1)

    fireEvent.keyDown(slider, { key: 'ArrowRight', shiftKey: true })
    expect(onChange).toHaveBeenLastCalledWith(11)

    fireEvent.keyDown(slider, { key: 'Home' })
    expect(onChange).toHaveBeenLastCalledWith(null)
  })
})
