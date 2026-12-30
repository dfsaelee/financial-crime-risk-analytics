import type { ReactNode } from 'react'
import Card from '../components/Card'
import {
  formatCount,
  formatPrecision,
  formatRecall,
  precision,
  QUEUE_NAMES,
  recall,
  results,
  type PeriodCounts,
  type QueueId,
} from '../evaluation/metrics'

const { queues, quietDays, reviewsPerDay } = results
const [flow, , , rules] = queues

const selectedClass = (id: QueueId) => (id === 'flow' ? 'selected' : undefined)

export default function EvaluationPage() {
  return (
    <>
      <div className="page-head">
        <h1>Evaluation</h1>
        <span className="range">
          {results.dataset} · Sept 7–16, 2022 · {reviewsPerDay} reviews/day
        </span>
        <p className="lead">
          Offline results on synthetic data. They do not change with the alert queue.
        </p>
      </div>
      <div className="grid">
        <SelectedQueue />
        <Limitations />
        <QueueComparison />
        <DayByDay />
        <div className="col-main">
          <FormatSplit />
        </div>
        <div className="col-side">
          <QuietDays />
        </div>
      </div>
    </>
  )
}

function SelectedQueue() {
  const { all } = flow
  const reviews = formatCount(all.reviewed)
  const found = formatCount(all.found)
  const positives = formatCount(all.positives)
  return (
    <section>
      <div className="card-head">
        <h2>Selected queue: flow-v1</h2>
      </div>
      <dl className="grid stats">
        <Stat name="Reviews" value={reviews}>
          {reviewsPerDay} a day for {flow.days.length} days
        </Stat>
        <Stat name="Synthetic positives found" value={found}>
          {formatCount(all.missed)} missed
        </Stat>
        <Stat name="Precision" value={formatPrecision(precision(all))}>
          {found} synthetic positives in {reviews} reviews
        </Stat>
        <Stat name="Recall" value={formatRecall(recall(all))}>
          {found} of {positives} synthetic positives
        </Stat>
      </dl>
    </section>
  )
}

function Stat({ name, value, children }: { name: string; value: string; children: ReactNode }) {
  return (
    <div className="card stat">
      <dt>{name}</dt>
      <dd className="score-figure">{value}</dd>
      <dd className="caption">{children}</dd>
    </div>
  )
}

function Limitations() {
  const { all, ach, nonAch } = flow
  const reviews = formatCount(all.reviewed)
  return (
    <Card title="What these results do not show">
      <ul className="notes">
        <li>
          A synthetic positive is a payment the data simulator marked as a target case. It is not an
          investigator’s finding.
        </li>
        <li>
          The data is synthetic. The training file and this one come from the same simulator, so
          results on real bank payments are unknown.
        </li>
        <li>
          All {formatCount(ach.reviewed)} flow-v1 reviews were ACH payments. All{' '}
          {formatCount(nonAch.missed)} non-ACH synthetic positives went unreviewed. The same is true
          of the Alternating models and Original model queues.
        </li>
        <li>
          Recall is low partly because review capacity is small. {reviews} reviews could find at
          most {reviews} of {formatCount(all.positives)} synthetic positives (
          {formatRecall(all.reviewed / all.positives)}).
        </li>
        <li>These offline results are separate from the open alerts in the queue.</li>
      </ul>
    </Card>
  )
}

function QueueComparison() {
  return (
    <Card title="Queue comparison">
      <DataTable name="Queue comparison">
        <thead>
          <tr>
            <th scope="col">Queue</th>
            <NumberHeaders
              names={['Reviews', 'Synthetic positives found', 'Missed', 'Precision', 'Recall']}
            />
          </tr>
        </thead>
        <tbody>
          {queues.map(({ id, all }) => (
            <tr key={id} className={selectedClass(id)}>
              <th scope="row">{QUEUE_NAMES[id]}</th>
              <NumberCells values={[all.reviewed, all.found, all.missed]} />
              <RateCells counts={all} />
            </tr>
          ))}
        </tbody>
      </DataTable>
      <p className="caption">
        Missed counts every synthetic positive a queue did not find. Shared rules could choose from{' '}
        {formatCount(rules.all.eligible)} of {formatCount(rules.all.transactions)} payments. The
        other queues could choose from all of them.
      </p>
    </Card>
  )
}

function DayByDay() {
  return (
    <Card title="Day by day">
      <DataTable name="Day by day">
        <thead>
          <tr>
            <th scope="col">Day</th>
            <NumberHeaders names={['Payments', 'Synthetic positives']} />
            {queues.map(({ id }) => (
              <th key={id} scope="col" className="num wrap">
                {QUEUE_NAMES[id]}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {flow.days.map(({ day, transactions, positives }, i) => (
            <tr key={day}>
              <th scope="row" className="mono">
                {day}
              </th>
              <NumberCells values={[transactions, positives]} />
              {queues.map(({ id, days }) => (
                <td key={id} className={id === 'flow' ? 'num selected' : 'num'}>
                  {formatCount(days[i].found)}
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </DataTable>
      <p className="caption">
        Each queue column shows the synthetic positives found in that day’s {reviewsPerDay} reviews.
      </p>
    </Card>
  )
}

function FormatSplit() {
  const groups = [
    { name: 'ACH', key: 'ach' },
    { name: 'Non-ACH', key: 'nonAch' },
  ] as const
  return (
    <Card title="ACH and other payments">
      <DataTable name="ACH and other payments" compact>
        <thead>
          <tr>
            <th scope="col">Queue</th>
            <NumberHeaders names={['Reviewed', 'Found', 'Missed', 'Precision', 'Recall']} />
          </tr>
        </thead>
        {groups.map(({ name, key }) => (
          <tbody key={key}>
            <tr>
              <th scope="rowgroup" colSpan={6}>
                <strong>{name}</strong>{' '}
                <span className="soft">
                  {formatCount(flow[key].transactions)} payments ·{' '}
                  {formatCount(flow[key].positives)} synthetic positives
                </span>
              </th>
            </tr>
            {queues.map(({ id, [key]: counts }) => (
              <tr key={id} className={selectedClass(id)}>
                <th scope="row" className="wrap">
                  {QUEUE_NAMES[id]}
                </th>
                <NumberCells values={[counts.reviewed, counts.found, counts.missed]} />
                <RateCells counts={counts} />
              </tr>
            ))}
          </tbody>
        ))}
      </DataTable>
      <p className="caption">
        Recall is the share of each group’s own synthetic positives. A dash means the queue reviewed
        none of that group.
      </p>
    </Card>
  )
}

function QuietDays() {
  const { all, busy, quiet } = quietDays
  const smallestDay = Math.min(...flow.days.map((day) => day.transactions))
  const periods = [
    { name: 'Sept 9–10 (busy)', counts: busy },
    { name: 'Sept 11–18 (quiet)', counts: quiet },
    { name: 'All ten days', counts: all },
  ]
  return (
    <Card
      title="Quiet days"
      aside={<span className="card-aside">HI-Small · Original model</span>}
    >
      <p className="card-text">
        Quiet days can make precision look high. On a smaller dataset, HI-Small, the Original model
        found {formatCount(all.found)} synthetic positives in {formatCount(all.reviewed)} reviews (
        {formatPrecision(precision(all))}). On the two busy days it found only{' '}
        {formatCount(busy.found)} in {formatCount(busy.reviewed)} (
        {formatPrecision(precision(busy))}). The other eight days had{' '}
        {formatCount(quiet.transactions)} payments, {formatCount(quiet.positives)} of them synthetic
        positives.
      </p>
      <DataTable name="Quiet days" compact>
        <thead>
          <tr>
            <th scope="col">Period</th>
            <NumberHeaders names={['Reviews', 'Found', 'Precision']} />
          </tr>
        </thead>
        <tbody>
          {periods.map(({ name, counts }) => (
            <tr key={name}>
              <th scope="row">{name}</th>
              <NumberCells values={[counts.reviewed, counts.found]} />
              <PrecisionCell counts={counts} />
            </tr>
          ))}
        </tbody>
      </DataTable>
      <p className="caption">
        flow-v1 has no result for quiet days. The smallest {results.dataset} day has{' '}
        {formatCount(smallestDay)} payments.
      </p>
    </Card>
  )
}

/** The wrapper takes focus so the keyboard can scroll a wide table sideways. */
function DataTable({
  name,
  compact,
  children,
}: {
  name: string
  compact?: boolean
  children: ReactNode
}) {
  return (
    <div className="table-wrap" role="region" aria-label={`${name} table`} tabIndex={0}>
      <table className={compact ? 'data-table compact' : 'data-table'} aria-label={name}>
        {children}
      </table>
    </div>
  )
}

function NumberHeaders({ names }: { names: string[] }) {
  return names.map((name) => (
    <th key={name} scope="col" className="num">
      {name}
    </th>
  ))
}

function NumberCells({ values }: { values: number[] }) {
  return values.map((value, i) => (
    <td key={i} className="num">
      {formatCount(value)}
    </td>
  ))
}

function PrecisionCell({ counts }: { counts: PeriodCounts }) {
  const rate = precision(counts)
  return (
    <td className="num">
      {rate === undefined ? (
        <>
          <span aria-hidden="true">{formatPrecision(rate)}</span>
          <span className="sr-only">no reviews</span>
        </>
      ) : (
        formatPrecision(rate)
      )}
    </td>
  )
}

function RateCells({ counts }: { counts: PeriodCounts }) {
  return (
    <>
      <PrecisionCell counts={counts} />
      <td className="num">{formatRecall(recall(counts))}</td>
    </>
  )
}
