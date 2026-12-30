import { Navigate, type RouteObject } from 'react-router-dom'
import App from './App'
import NotFoundPage from './pages/NotFoundPage'

export const routes: RouteObject[] = [
  {
    path: '/',
    element: <App />,
    children: [
      { index: true, element: <Navigate to="/alerts" replace /> },
      { path: '*', element: <NotFoundPage /> },
    ],
  },
]
