import type { ReactNode } from 'react'
import { useParams } from 'react-router-dom'
import { ApiError, getAlert } from '../api/client'
import type { AlertDetail } from '../api/types'
import { useApi } from '../api/useApi'
import BackLink from '../components/BackLink'
import ContextCard from '../components/ContextCard'
import DecisionForm from '../components/DecisionForm'
import HistoryList from '../components/HistoryList'
import IndicatorsCard from '../components/IndicatorsCard'
import PaymentCard from '../components/PaymentCard'
import ScoreCard from '../components/ScoreCard'
import { ErrorView, Loading } from '../components/StateViews'
import StatusBadge from '../components/StatusBadge'
import { formatScore } from '../format'

export default function AlertPage() {
  const { id = '' } = useParams()
  const isValid = /^[1-9]\d*$/.test(id) && Number.isSafeInteger(Number(id))
  return (
    <>
      <BackLink />
      {isValid ? <AlertView key={id} id={Number(id)} /> : <AlertNotFound />}
    </>
  )
}

function AlertView({ id }: { id: number }) {
  const { data, error, loading, reload } = useApi(() => getAlert(id), [id])

  if (!data && error instanceof ApiError && error.status === 404) return <AlertNotFound />
  return (
    <>
      <div className="alert-head">
        <h1>Alert #{id}</h1>
        {data && <AlertFacts alert={data} />}
      </div>
      {data ? (
        <AlertCards alert={data}>
          <DecisionForm
            alertId={id}
            status={data.status}
            refreshing={loading}
            refreshError={error?.message}
            onRefresh={reload}
          />
        </AlertCards>
      ) : error ? (
        <ErrorView title="Could not load this alert" message={error.message} onRetry={reload} />
      ) : (
        <Loading>Loading alert…</Loading>
      )}
    </>
  )
}

function AlertFacts({ alert }: { alert: AlertDetail }) {
  return (
    <>
      <StatusBadge status={alert.status} />
      <div className="facts">
        <span>
          Rank <span className="tabular">{alert.rank}</span> on{' '}
          <span className="tabular">{alert.day}</span>
        </span>
        <span>
          Model score <span className="tabular">{formatScore(alert.score)}</span>
        </span>
        <span>{alert.format}</span>
      </div>
    </>
  )
}

function AlertCards({ alert, children }: { alert: AlertDetail; children: ReactNode }) {
  return (
    <div className="grid">
      <div className="col-main stack">
        <PaymentCard alert={alert} />
        <ContextCard alert={alert} />
      </div>
      <div className="col-side stack">
        <ScoreCard alert={alert} />
        <IndicatorsCard drivers={alert.drivers} />
      </div>
      {children}
      <HistoryList history={alert.history} />
    </div>
  )
}

function AlertNotFound() {
  return (
    <div className="state">
      <h1 className="state-title">Alert not found</h1>
      No alert has this ID.
    </div>
  )
}
