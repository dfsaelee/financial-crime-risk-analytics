import type { Decision } from '../api/types'
import { ACTION_STATUS, formatDecisionTime } from '../format'
import Card from './Card'
import StatusBadge from './StatusBadge'

export default function HistoryList({ history }: { history: Decision[] }) {
  return (
    <Card title="History" aside={<span className="card-aside">oldest first</span>}>
      {history.length === 0 ? (
        <p className="card-empty">No decisions yet.</p>
      ) : (
        <ol className="history">
          {history.map((decision, index) => (
            // History is append-only, so the index is a stable key.
            <li key={index}>
              <div className="meta">
                {formatDecisionTime(decision.timestamp)} · {decision.actor} ·{' '}
                <StatusBadge status={ACTION_STATUS[decision.action] ?? decision.action} />
              </div>
              <p className="note">{decision.note}</p>
            </li>
          ))}
        </ol>
      )}
    </Card>
  )
}
