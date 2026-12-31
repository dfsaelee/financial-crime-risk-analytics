import type { AlertDetail } from '../api/types'
import { formatMillionths, splitAccount } from '../format'
import Card from './Card'

/** The one place accounts are rendered, so they can become links later. */
function AccountText({ value }: { value: string }) {
  const { bank, account } = splitAccount(value)
  return (
    <>
      {bank && <span className="bank">{bank} · </span>}
      <span className="tabular">{account}</span>
    </>
  )
}

export default function PaymentCard({ alert }: { alert: AlertDetail }) {
  return (
    <Card title="Payment">
      <dl className="kv">
        <dt>Time (as recorded)</dt>
        <dd className="tabular">{alert.timestamp}</dd>
        <dt>Sender</dt>
        <dd>
          <AccountText value={alert.sender} />
        </dd>
        <dt>Recipient</dt>
        <dd>
          <AccountText value={alert.recipient} />
        </dd>
        <dt>Paid</dt>
        <dd>
          <span className="tabular">{formatMillionths(alert.amount_millionths)}</span> {alert.currency}
        </dd>
        <dt>Received</dt>
        <dd>
          <span className="tabular">{formatMillionths(alert.received_millionths)}</span>{' '}
          {alert.receiving_currency}
        </dd>
        <dt>Format</dt>
        <dd>{alert.format}</dd>
        <dt>Source row</dt>
        <dd className="tabular">{alert.row}</dd>
      </dl>
    </Card>
  )
}
