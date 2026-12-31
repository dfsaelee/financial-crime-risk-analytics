import { useRef } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { listAlerts } from '../api/client'
import type { AlertPage } from '../api/types'
import { useApi } from '../api/useApi'
import AlertTable from '../components/AlertTable'
import Filters from '../components/Filters'
import Pagination from '../components/Pagination'
import { Empty, ErrorView } from '../components/StateViews'

const PAGE_SIZE = 50

/** Anything that is not a usable page number means page 1. */
function parsePage(value: string | null): number {
  const page = /^[1-9]\d*$/.test(value ?? '') ? Number(value) : 1
  return Number.isSafeInteger(page * PAGE_SIZE) ? page : 1
}

function queueParams(day: string, status: string, page = 1): URLSearchParams {
  const params = new URLSearchParams()
  if (day) params.set('day', day)
  if (status) params.set('status', status)
  if (page > 1) params.set('page', String(page))
  return params
}

function rangeText({ items, total }: AlertPage, offset: number): string {
  if (total === 0) return 'No results'
  if (items.length === 0) return `${total} in total`
  return `Showing ${offset + 1}–${offset + items.length} of ${total}`
}

export default function QueuePage() {
  // The URL holds all view state, so refresh, Back and shared links keep the view.
  const [searchParams, setSearchParams] = useSearchParams()
  const day = searchParams.get('day') ?? ''
  const status = searchParams.get('status') ?? ''
  const page = parsePage(searchParams.get('page'))
  const offset = (page - 1) * PAGE_SIZE

  const { data, error, reload } = useApi(
    () => listAlerts({ day, status, limit: PAGE_SIZE, offset }),
    [day, status, offset],
  )

  const heading = useRef<HTMLHeadingElement>(null)

  /** For buttons that disappear with the results: focus would otherwise fall to <body>. */
  function replaceResults(params: URLSearchParams) {
    setSearchParams(params)
    heading.current?.focus()
  }
  const goToPage = (next: number) => replaceResults(queueParams(day, status, next))
  const clearFilters = () => replaceResults(queueParams('', ''))

  function renderResults() {
    if (error) {
      return (
        <div className="table-wrap">
          <ErrorView title="Could not load alerts" message={error.message} onRetry={reload} />
        </div>
      )
    }
    if (data?.items.length === 0) {
      return <div className="table-wrap">{renderEmpty(data.total)}</div>
    }
    return (
      <>
        <AlertTable alerts={data?.items} />
        {data && (
          <Pagination
            page={page}
            pageCount={Math.ceil(data.total / PAGE_SIZE)}
            onPage={goToPage}
          />
        )}
      </>
    )
  }

  function renderEmpty(total: number) {
    if (total > 0) {
      return (
        <Empty
          title="This page is empty."
          action={
            <button type="button" className="btn" onClick={() => goToPage(1)}>
              Go to page 1
            </button>
          }
        >
          The last page is {Math.ceil(total / PAGE_SIZE)}.
        </Empty>
      )
    }
    if (day || status) {
      return (
        <Empty
          title="No alerts match these filters."
          action={
            <button type="button" className="btn" onClick={clearFilters}>
              Clear filters
            </button>
          }
        />
      )
    }
    return (
      <Empty title="No alerts yet.">
        <Link to="/replay">Replay a day</Link> to create the queue.
      </Empty>
    )
  }

  return (
    <>
      <div className="page-head">
        <h1 ref={heading} tabIndex={-1}>
          Alert queue
        </h1>
        {data && <span className="range">{rangeText(data, offset)}</span>}
        <p className="lead">
          This queue shows the 100 payments a day that our model ranked most worth reviewing. All
          data is synthetic, from the IBM AML dataset.
        </p>
      </div>
      <Filters
        day={day}
        status={status}
        onChange={(next, options) => setSearchParams(queueParams(next.day, next.status), options)}
      />
      {renderResults()}
    </>
  )
}
