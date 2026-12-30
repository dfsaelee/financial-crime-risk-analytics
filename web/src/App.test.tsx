import { render, screen } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { expect, test } from 'vitest'
import App from './App'

test('marks the queue as current and keeps Evaluation disabled', () => {
  render(
    <MemoryRouter initialEntries={['/alerts/1']}>
      <App />
    </MemoryRouter>,
  )

  expect(screen.getByRole('link', { name: 'Alert queue' })).toHaveAttribute('aria-current', 'page')
  expect(screen.getByText('Evaluation (soon)')).toHaveAttribute('aria-disabled', 'true')
  expect(screen.queryByRole('link', { name: /evaluation/i })).not.toBeInTheDocument()
})
