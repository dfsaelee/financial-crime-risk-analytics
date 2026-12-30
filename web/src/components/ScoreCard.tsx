import type { AlertDetail } from '../api/types'
import { formatScore } from '../format'
import Card from './Card'

export default function ScoreCard({ alert }: { alert: AlertDetail }) {
  return (
    <Card title="Model score" aside={<span className="chip">{alert.model_version}</span>}>
      <div className="score-line">
        <span className="score-figure">{formatScore(alert.score)}</span>
        <span>
          Rank {alert.rank} on {alert.day}
        </span>
      </div>
      <p className="caption">
        A prioritization signal for review order. It is not a measure of wrongdoing.
      </p>
    </Card>
  )
}
