import { Link, NavLink, Outlet } from 'react-router-dom'

const NAV_ITEMS = [
  { text: 'Alert queue', to: '/alerts' },
  { text: 'Replay', to: '/replay' },
  { text: 'Evaluation', to: '/evaluation' },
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
          {NAV_ITEMS.map(({ text, to }) => (
            <NavLink key={to} to={to}>
              {text}
            </NavLink>
          ))}
        </nav>
      </header>
      <main className="main">
        <Outlet />
      </main>
    </>
  )
}
