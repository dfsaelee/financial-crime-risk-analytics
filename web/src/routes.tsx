import { Navigate, type RouteObject } from 'react-router-dom'
import App from './App'
import AlertPage from './pages/AlertPage'
import EvaluationPage from './pages/EvaluationPage'
import NotFoundPage from './pages/NotFoundPage'
import QueuePage from './pages/QueuePage'

export const routes: RouteObject[] = [
  {
    path: '/',
    element: <App />,
    children: [
      { index: true, element: <Navigate to="/alerts" replace /> },
      { path: 'alerts', element: <QueuePage /> },
      { path: 'alerts/:id', element: <AlertPage /> },
      { path: 'evaluation', element: <EvaluationPage /> },
      { path: '*', element: <NotFoundPage /> },
    ],
  },
]
