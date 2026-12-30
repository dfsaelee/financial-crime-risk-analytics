import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { expect, test } from 'vitest'
import App from './App'

test.each([
  ['/alerts/1', 'Alert queue', 'Evaluation'],
  ['/evaluation', 'Evaluation', 'Alert queue'],
])('%s marks only %s as current', (url, current, other) => {
  render(
    <MemoryRouter initialEntries={[url]}>
      <App />
    </MemoryRouter>,
  )

  expect(screen.getByRole('link', { name: current })).toHaveAttribute('aria-current', 'page')
  expect(screen.getByRole('link', { name: other })).not.toHaveAttribute('aria-current')
})

test('lists the pages in order', () => {
  render(
    <MemoryRouter initialEntries={['/replay']}>
      <App />
    </MemoryRouter>,
  )

  const nav = screen.getByRole('navigation', { name: 'Main' })
  expect([...nav.querySelectorAll('a')].map((a) => a.textContent)).toEqual([
    'Alert queue',
    'Replay',
    'Evaluation',
  ])
  expect(screen.getByRole('link', { name: 'Replay' })).toHaveAttribute('aria-current', 'page')
})
