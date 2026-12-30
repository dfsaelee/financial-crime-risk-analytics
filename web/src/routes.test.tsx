import { render, screen } from '@testing-library/react'
import { createMemoryRouter, RouterProvider } from 'react-router-dom'
import { expect, test } from 'vitest'
import { routes } from './routes'

test('an unknown URL shows not found with a link to the queue', () => {
  const router = createMemoryRouter(routes, { initialEntries: ['/no/such/page'] })
  render(<RouterProvider router={router} />)

  expect(screen.getByRole('heading', { name: 'Page not found' })).toBeInTheDocument()
  expect(screen.getByRole('link', { name: 'Go to alert queue' })).toHaveAttribute('href', '/alerts')
})

test('/evaluation opens the evaluation page', () => {
  const router = createMemoryRouter(routes, { initialEntries: ['/evaluation'] })
  render(<RouterProvider router={router} />)

  expect(screen.getByRole('heading', { level: 1, name: 'Evaluation' })).toBeInTheDocument()
})
