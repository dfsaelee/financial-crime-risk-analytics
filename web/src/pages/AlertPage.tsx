import { useParams } from 'react-router-dom'
import { ApiError, getAlert } from '../api/client'
import type { AlertDetail } from '../api/types'
import { useApi } from '../api/useApi'
import BackLink from '../components/BackLink'
import ContextCard from '../components/ContextCard'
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
  const { data, error, reload } = useApi(() => getAlert(id), [id])

  if (!data && error instanceof ApiError && error.status === 404) return <AlertNotFound />
  return (
    <>
      <div className="alert-head">
        <h1>Alert #{id}</h1>
        {data && <AlertFacts alert={data} />}
      </div>
      {data ? (
        <AlertCards alert={data} />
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
          Rank <span className="mono">{alert.rank}</span> on{' '}
          <span className="mono">{alert.day}</span>
        </span>
        <span>
          Model score <span className="mono">{formatScore(alert.score)}</span>
        </span>
        <span>{alert.format}</span>
      </div>
    </>
  )
}

function AlertCards({ alert }: { alert: AlertDetail }) {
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
