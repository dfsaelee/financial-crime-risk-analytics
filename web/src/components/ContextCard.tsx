import { Fragment } from 'react'
import type { AlertDetail } from '../api/types'
import { EARLIER_ACTIVITY_LABELS } from '../format'
import Card from './Card'

export default function ContextCard({ alert }: { alert: AlertDetail }) {
  const earlier = alert.earlier_same_day
  return (
    <Card title="Earlier activity today">
      {earlier ? (
        <>
          <dl className="kv kv-num">
            {EARLIER_ACTIVITY_LABELS.map(([field, label]) => (
              <Fragment key={field}>
                <dt>{label}</dt>
                <dd className="num">{earlier[field]}</dd>
              </Fragment>
            ))}
            <dt>Sender in the 60 minutes before</dt>
            <dd className="num">
              {alert.sender_sent_last_hour} sent, {alert.sender_received_last_hour} received
            </dd>
          </dl>
          <p className="caption">
            Recorded when the day was scored. Counts only payments in earlier minutes of the same
            day.
          </p>
        </>
      ) : (
        <p className="card-empty">Earlier activity was not recorded for this alert.</p>
      )}
    </Card>
  )
}
