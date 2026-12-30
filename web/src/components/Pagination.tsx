interface Props {
  page: number
  pageCount: number
  onPage: (page: number) => void
}

export default function Pagination({ page, pageCount, onPage }: Props) {
  return (
    <nav className="pager" aria-label="Pages">
      <button type="button" className="btn" disabled={page <= 1} onClick={() => onPage(page - 1)}>
        ‹ Previous
      </button>
      <span className="pos">
        Page {page} of {pageCount}
      </span>
      <button
        type="button"
        className="btn"
        disabled={page >= pageCount}
        onClick={() => onPage(page + 1)}
      >
        Next ›
      </button>
    </nav>
  )
}
