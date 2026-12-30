/** Shared paper backdrop: the grid + lime/blue glows from the homepage hero. */
export function SiteBackdrop() {
  return (
    <div className='site-backdrop' aria-hidden='true'>
      <div className='site-backdrop-grid'></div>
      <div className='site-backdrop-lime'></div>
      <div className='site-backdrop-blue'></div>
    </div>
  )
}
