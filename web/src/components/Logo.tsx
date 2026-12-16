export function Logo({ className = 'w-5 h-5' }: { className?: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      className={className}
      aria-hidden="true"
    >
      <path d="M12 2v2" />
      <path d="M5.5 7.5 7 9" />
      <path d="M18.5 7.5 17 9" />
      <rect x="9" y="7" width="6" height="4" rx="1" />
      <path d="M8.5 21h7" />
      <path d="M9.5 11 8.5 21" />
      <path d="M14.5 11 15.5 21" />
      <path d="M9.1 16h5.8" />
    </svg>
  )
}
