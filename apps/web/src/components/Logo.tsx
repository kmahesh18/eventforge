export function LogoMark({ size = 26 }: { size?: number }) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 32 32"
      fill="none"
      aria-hidden="true"
      className="shrink-0"
    >
      <rect width="32" height="32" rx="7" fill="var(--ef-ink)" />
      <path
        d="M9 11.5C9 9.567 10.567 8 12.5 8H22"
        stroke="var(--ef-bg)"
        strokeWidth="2.5"
        strokeLinecap="round"
      />
      <path
        d="M9 16H18.5"
        stroke="var(--ef-accent)"
        strokeWidth="2.5"
        strokeLinecap="round"
      />
      <path
        d="M9 20.5C9 22.433 10.567 24 12.5 24H22"
        stroke="var(--ef-bg)"
        strokeWidth="2.5"
        strokeLinecap="round"
      />
      <circle cx="23" cy="16" r="2.4" fill="var(--ef-accent)" />
    </svg>
  );
}

export function LogoWordmark({ size = 26 }: { size?: number }) {
  return (
    <span className="inline-flex items-center gap-2.5 select-none">
      <LogoMark size={size} />
      <span className="text-[1.05rem] font-medium tracking-[-0.02em] text-[var(--ef-ink)]">
        Event<span className="font-editorial italic text-[1.2rem] font-normal">Forge</span>
      </span>
    </span>
  );
}
