import type { Driver } from '../api/types'
import { describeIndicator, effectDirection, formatEffect, sortIndicators } from '../format'
import Card from './Card'

export default function IndicatorsCard({ drivers }: { drivers: Driver[] | null }) {
  if (!drivers?.length) {
    return (
      <Card title="Model indicators">
        <p className="card-empty">No model indicators were recorded.</p>
      </Card>
    )
  }

  const sorted = sortIndicators(drivers)
  // `|| 1` avoids dividing by zero when every effect is 0.
  const largest = Math.abs(sorted[0].log_odds_effect) || 1
  return (
    <Card title="Model indicators" aside={<span className="card-aside">effect</span>}>
      <ul className="indicators">
        {sorted.map((driver) => (
          <IndicatorRow key={driver.feature} driver={driver} largest={largest} />
        ))}
      </ul>
      <p className="caption">
        Effects show how each input moved this score in the model. They are not proven causes.
      </p>
    </Card>
  )
}

function IndicatorRow({ driver, largest }: { driver: Driver; largest: number }) {
  const effect = driver.log_odds_effect
  const { label, value } = describeIndicator(driver)
  const { arrow, text } = effectDirection(effect)
  return (
    <li>
      <span className="arrow" aria-hidden="true">
        {arrow}
      </span>
      <span>
        {label}
        {value && <span className="value">{value}</span>}
        <span className="sr-only"> {text}</span>
      </span>
      <span className="bar" aria-hidden="true">
        <span style={{ width: `${(Math.abs(effect) / largest) * 100}%` }} />
      </span>
      <span className="num">{formatEffect(effect)}</span>
    </li>
  )
}
