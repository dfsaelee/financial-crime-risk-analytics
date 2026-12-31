import {
  formatCount,
  formatPrecision,
  formatRecall,
  precision,
  QUEUE_NAMES,
  recall,
  results,
} from '../evaluation/metrics'

const { queues, quietDays } = results
const [flow] = queues

export default function EvaluationPage() {
  const smallestDay = Math.min(...flow.days.map((day) => day.transactions))
  return (
    <article className="writeup">
      <h1>Evaluation</h1>
      <p>
        An analyst can review 100 payments a day. Which 100? This compares four ways of choosing
        them over ten days of synthetic data (HI-Medium, {formatCount(flow.all.transactions)}{' '}
        payments).
      </p>
      <div className="table-wrap" role="region" aria-label="Results table" tabIndex={0}>
        <table className="data-table" aria-label="Results">
          <thead>
            <tr>
              <th scope="col">Queue</th>
              <th scope="col" className="num">
                Found
              </th>
              <th scope="col" className="num">
                Precision
              </th>
              <th scope="col" className="num">
                Recall
              </th>
            </tr>
          </thead>
          <tbody>
            {queues.map(({ id, all }) => (
              <tr key={id} className={id === 'flow' ? 'selected' : undefined}>
                <th scope="row">{QUEUE_NAMES[id]}</th>
                <td className="num">{formatCount(all.found)}</td>
                <td className="num">{formatPrecision(precision(all))}</td>
                <td className="num">{formatRecall(recall(all))}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <p className="caption">
        Found is how many of the simulator’s {formatCount(flow.all.positives)} target payments
        turned up in {formatCount(flow.all.reviewed)} reviews.
      </p>
      <p>
        The original model first scored {formatPrecision(precision(quietDays.all))} precision on a
        smaller file, HI-Small. Most of that came from eight nearly empty days. On the two busy
        days it managed {formatPrecision(precision(quietDays.busy))}.
      </p>
      <p>
        flow-v1 adds more account history, such as how a payment compares with the amounts the
        account sent and received earlier that day. Both models were trained on HI-Small and then
        run unchanged on HI-Medium, where even the smallest day has {formatCount(smallestDay)}{' '}
        payments. flow-v1 found the most on all ten days. Alternating between the two models did
        worse than using flow-v1 alone.
      </p>
      <p>
        Its blind spot is payment type. Every payment it picked was ACH, so it missed all{' '}
        {formatCount(flow.nonAch.missed)} targets in other formats.
      </p>
    </article>
  )
}
