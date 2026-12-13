export function SeriesWash({ id }: { id: string }) {
  return <defs>
    <linearGradient id={id} x2="0" y2="1">
      <stop stopColor="var(--s1)" stopOpacity=".24" />
      <stop offset="1" stopColor="var(--s1)" stopOpacity=".01" />
    </linearGradient>
  </defs>;
}
