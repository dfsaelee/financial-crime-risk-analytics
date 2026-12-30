import { Link, NavLink, Outlet } from 'react-router-dom'

// An item without a path is shown as disabled.
const NAV_ITEMS: { text: string; to?: string }[] = [
  { text: 'Alert queue', to: '/alerts' },
  { text: 'Evaluation (soon)' },
]

export default function App() {
  return (
    <>
      <header className="app-header">
        <Link className="brand" to="/alerts" aria-label="Financial Crime Review">
          <span className="brand-mark" aria-hidden="true" />
          <span className="brand-text">Financial Crime Review</span>
        </Link>
        <nav className="nav" aria-label="Main">
          {NAV_ITEMS.map(({ text, to }) =>
            to ? (
              <NavLink key={text} to={to}>
                {text}
              </NavLink>
            ) : (
              <span key={text} aria-disabled="true">
                {text}
              </span>
            ),
          )}
        </nav>
      </header>
      <main className="main">
        <Outlet />
      </main>
    </>
  )
}
