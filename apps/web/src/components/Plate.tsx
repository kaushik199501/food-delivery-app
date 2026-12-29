/**
 * A thali seen from above, filled by cuisine. It stands in wherever a kitchen
 * has no photo yet, so the page never shows grey boxes or stock pictures.
 */
const FILL: Record<string, string> = {
  bengali: "bengali", seafood: "seafood", thali: "bengali", biryani: "biryani", mughlai: "mughlai", "north indian": "mughlai",
  chinese: "noodles", rolls: "roll", "street food": "street", "south indian": "dosa", cafe: "cafe", continental: "cafe",
  desserts: "sweets", sweets: "sweets",
};

export function Plate({ cuisines, className }: { cuisines: readonly string[]; className?: string }) {
  const kind = cuisines.map((c) => FILL[c.toLowerCase()]).find(Boolean) ?? "bengali";
  return (
    <svg viewBox="0 0 200 200" className={className ? `plate ${className}` : "plate"} aria-hidden="true" focusable="false">
      <circle cx="100" cy="100" r="97" fill="#3b1538" />
      <circle cx="100" cy="100" r="91" fill="#fbeecb" />
      <circle cx="100" cy="100" r="80" fill="none" stroke="#e3cd94" strokeWidth="2" />
      {FOOD[kind]}
    </svg>
  );
}

const bowl = (x: number, y: number, fill: string, r = 24) => (
  <>
    <circle cx={x} cy={y} r={r} fill="#3b1538" />
    <circle cx={x} cy={y} r={r - 4} fill={fill} />
  </>
);
const leaf = (x: number, y: number, a: number) => <path d="M0 0C6-9 18-9 25 0C18 9 6 9 0 0Z" fill="#1f7a3a" transform={`translate(${x} ${y}) rotate(${a})`} />;
const dots = (pts: [number, number][], fill: string, r = 3) => pts.map(([x, y]) => <circle key={`${x}-${y}`} cx={x} cy={y} r={r} fill={fill} />);

const FOOD: Record<string, React.ReactNode> = {
  // Rice, dal, a fish curry and a slice of begun bhaja.
  bengali: (
    <>
      <path d="M58 128C50 94 80 76 104 82C132 88 136 124 118 140C98 156 66 154 58 128Z" fill="#fff" stroke="#e3cd94" strokeWidth="3" />
      {bowl(68, 60, "#f2b705")}
      {bowl(128, 56, "#d9731a")}
      <circle cx="148" cy="108" r="19" fill="#3b1538" />
      <circle cx="148" cy="108" r="14" fill="#e9d6a4" />
      {dots([[143, 104], [152, 105], [147, 113]], "#a5814a", 2)}
      {leaf(122, 150, -20)}
    </>
  ),
  // A whole fish in mustard gravy.
  seafood: (
    <>
      <ellipse cx="100" cy="104" rx="66" ry="44" fill="#f2b705" />
      <path d="M48 104C64 74 112 72 134 100L156 80C152 96 152 112 156 128L134 108C112 136 64 134 48 104Z" fill="#8fa6b5" stroke="#3b1538" strokeWidth="4" strokeLinejoin="round" />
      <circle cx="66" cy="99" r="4" fill="#3b1538" />
      <path d="M84 88c6 10 6 22 0 32M100 86c6 12 6 24 0 36" fill="none" stroke="#3b1538" strokeWidth="3" strokeLinecap="round" />
      {leaf(92, 56, 12)}
    </>
  ),
  // Kolkata biryani: saffron rice, the potato and the egg.
  biryani: (
    <>
      <path d="M36 108C34 66 74 42 108 48C148 54 172 90 158 124C144 156 58 160 36 108Z" fill="#f2b705" />
      <path d="M60 80l12 5M88 66l12-4M122 74l11 7M140 104l12 2M52 112l12-3M74 132l12 4M112 138l12-4M96 98l10 6M134 126l9-8" stroke="#fff" strokeWidth="6" strokeLinecap="round" />
      <path d="M58 98l12-6M104 78l8 9M124 108l-9 8M84 116l10-3" stroke="#d9731a" strokeWidth="6" strokeLinecap="round" />
      <ellipse cx="126" cy="92" rx="21" ry="16" fill="#e2a03a" stroke="#a5611a" strokeWidth="3" />
      <ellipse cx="78" cy="108" rx="18" ry="14" fill="#fff" />
      <circle cx="78" cy="108" r="8" fill="#f08c1d" />
      {leaf(96, 134, -30)}
    </>
  ),
  // Tandoori pieces, naan and gravy.
  mughlai: (
    <>
      <path d="M42 92C44 58 92 44 108 72C122 96 100 142 72 142C48 142 40 118 42 92Z" fill="#f1d9a2" stroke="#c98f3c" strokeWidth="3" />
      {dots([[62, 88], [80, 76], [88, 102], [66, 116]], "#b9772c", 5)}
      {bowl(134, 78, "#c2461c", 32)}
      <path d="M122 76c8-8 16-8 24 0" fill="none" stroke="#fff" strokeWidth="4" strokeLinecap="round" />
      {leaf(116, 136, 8)}
      <circle cx="140" cy="126" r="9" fill="none" stroke="#a8437c" strokeWidth="5" />
    </>
  ),
  noodles: (
    <>
      <circle cx="100" cy="104" r="60" fill="#f1c45a" />
      <path d="M52 104c10-34 40-34 48 0s38 34 48 0M58 82c14 26 34 26 42 0s30-26 42 2M58 128c12-24 34-24 42 0s32 20 42-4" fill="none" stroke="#c98224" strokeWidth="6" strokeLinecap="round" />
      {dots([[78, 98], [124, 88], [106, 128]], "#c2261c", 6)}
      {leaf(66, 122, 20)}
      {leaf(114, 70, -14)}
      <path d="M118 20L78 176M134 24L94 180" stroke="#3b1538" strokeWidth="5" strokeLinecap="round" />
    </>
  ),
  // Two kathi rolls in paper.
  roll: (
    <>
      {[0, 1].map((n) => (
        <g key={n} transform={`translate(${62 + n * 44} ${44 + n * 12}) rotate(18)`}>
          <rect width="38" height="104" rx="19" fill="#e8b45c" stroke="#a5611a" strokeWidth="3" />
          <path d="M0 46h38v40a19 19 0 0 1-38 0Z" fill="#fff" stroke="#3b1538" strokeWidth="3" />
          <ellipse cx="19" cy="15" rx="13" ry="10" fill="#7a3b16" />
          {dots([[13, 13], [22, 10]], "#c2261c", 3.5)}
          {dots([[19, 19]], "#1f7a3a", 3.5)}
        </g>
      ))}
    </>
  ),
  // Phuchka and tamarind water.
  street: (
    <>
      {([[66, 72], [104, 58], [58, 112], [96, 98]] as const).map(([x, y]) => (
        <g key={x}>
          <circle cx={x} cy={y} r="21" fill="#e2a03a" stroke="#a5611a" strokeWidth="3" />
          <ellipse cx={x} cy={y - 3} rx="11" ry="8" fill="#5a3a12" />
          {dots([[x - 3, y - 4], [x + 4, y - 2]], "#9ccb4a", 3)}
        </g>
      ))}
      {bowl(138, 116, "#7a4a1a", 32)}
      {leaf(126, 112, 10)}
    </>
  ),
  dosa: (
    <>
      <path d="M34 118L150 54C164 48 172 66 160 76L52 146C38 152 26 126 34 118Z" fill="#e2a03a" stroke="#a5611a" strokeWidth="4" />
      {bowl(74, 62, "#fff")}
      {bowl(136, 132, "#c2461c", 26)}
      {dots([[70, 58], [80, 65]], "#1f7a3a", 3)}
    </>
  ),
  // A cup, a chop and toast.
  cafe: (
    <>
      <circle cx="78" cy="92" r="40" fill="#fff" stroke="#3b1538" strokeWidth="4" />
      <circle cx="78" cy="92" r="29" fill="#a5611a" />
      <path d="M62 92c8-12 24-12 32 0" fill="none" stroke="#f1d9a2" strokeWidth="5" strokeLinecap="round" />
      <path d="M116 82c12-4 16 20 2 20" fill="none" stroke="#3b1538" strokeWidth="6" />
      <rect x="112" y="116" width="46" height="34" rx="8" transform="rotate(-14 135 133)" fill="#e2a03a" stroke="#a5611a" strokeWidth="3" />
      <rect x="86" y="140" width="36" height="22" rx="11" fill="#7a3b16" />
    </>
  ),
  // Rosogolla, sandesh and pantua.
  sweets: (
    <>
      {dots([[76, 76], [112, 68], [94, 106]], "#d8ccb8", 24)}
      {dots([[76, 74], [112, 66], [94, 104]], "#fff", 22)}
      <circle cx="136" cy="110" r="21" fill="#7a3b16" />
      <rect x="54" y="120" width="34" height="28" rx="6" fill="#f1d9a2" stroke="#c98f3c" strokeWidth="3" />
      {leaf(60, 134, 0)}
      <path d="M126 104c4-6 10-8 16-6" fill="none" stroke="#e2a03a" strokeWidth="4" strokeLinecap="round" />
    </>
  ),
};
