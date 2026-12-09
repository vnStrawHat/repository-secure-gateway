import { cn } from "@/lib/utils";

/** The product mark (specs 056, 073): the logo's package, an isometric cube in the text colour with its top face in the accent. 28px unless sized. */
export function Logo({ className }: { className?: string }) {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 28 28"
      fill="none"
      stroke="currentColor"
      strokeWidth="2.25"
      strokeLinejoin="round"
      strokeLinecap="round"
      className={cn("size-7 shrink-0 text-foreground", className)}
    >
      <path d="M14 3 23.5 8.5 14 14 4.5 8.5Z" stroke="none" className="fill-primary" />
      <path d="M14 3 23.5 8.5V19.5L14 25 4.5 19.5V8.5ZM4.5 8.5 14 14 23.5 8.5M14 14V25" />
    </svg>
  );
}

// The full logo's pencil lines, in the 680-wide frame of docs/assets/logo-*.svg: [x1, y1, x2, y2] and [cx, cy, r].
const guides = [
  [18, 77, 9999, 77], [18, 203, 9999, 203], [83.44, 56, 83.44, 224], [192.56, 56, 192.56, 224],
  [113.45, 62.83, 217.11, 122.67], [50.7, 89.6, 225.3, 190.4], [58.89, 157.32, 162.55, 217.18],
  [162.55, 62.83, 58.89, 122.67], [225.3, 89.6, 50.7, 190.4], [217.11, 157.32, 113.45, 217.18],
  [290, 62, 290, 218], [298, 62, 298, 218], [306, 62, 306, 218], [424, 62, 424, 218], [546, 62, 546, 218],
  [290, 140, 374, 216], [491, 96, 491, 184], [601, 96, 601, 184],
];
const axes = [[18, 140, 9999, 140], [138, 54, 138, 226]];
const circles = [
  [138, 140, 63], [332, 112.5, 19.5], [332, 112.5, 27.5], [332, 112.5, 35.5], [424, 112.5, 19.5], [424, 112.5, 27.5], [424, 112.5, 35.5],
  [424, 167.5, 19.5], [424, 167.5, 27.5], [424, 167.5, 35.5], [546, 140, 47], [546, 140, 55], [546, 140, 63],
];
const line = ([x1, y1, x2, y2]: number[]) => `M${x1} ${y1}L${x2} ${y2}`;

/**
 * The full logo as the sidebar's head (spec 073): one drawing as wide as the head. Left, the cube and the letters
 * "RSG" over the pencil lines that built them, one face still being shaded; the cap, centre and base lines run on
 * to the right edge, where the name is lettered on them like a drawing's title block. Pencil is the accent, ink
 * the text colour. Two layers of one scale: the first holds to the left edge, the second to the right.
 */
export function LogoFull({ className }: { className?: string }) {
  const layer = { fill: "none", strokeLinecap: "round", strokeLinejoin: "round", className: "absolute inset-0 size-full" } as const;
  const pencil = "stroke-primary/60 [&>*]:[vector-effect:non-scaling-stroke]";
  return (
    <span aria-hidden="true" className={cn("relative block h-8 w-full min-w-0 text-foreground", className)}>
      {/* The frame starts 8px (at this size) left of the cube's ink: the cube stands on the column of the navigation's icons. */}
      <svg viewBox="35 54 601 172" preserveAspectRatio="xMinYMid meet" {...layer}>
        <g className={pencil} strokeWidth="0.6">
          <path d={guides.map(line).join("")} />
          <path d={axes.map(line).join("")} strokeDasharray="4 1.5 1 1.5" />
          {circles.map(([cx, cy, r]) => (
            <circle key={`${cx} ${cy} ${r}`} cx={cx} cy={cy} r={r} />
          ))}
        </g>
        <path d="M138 77 192.56 108.5 138 140 83.44 108.5Z" className="fill-primary" />
        <g stroke="currentColor">
          <path d="M146 194 187 153M159 190 187 162M180 178 187 171M143 188 166 165" strokeWidth="2.5" />
          <path d="M138 77 192.56 108.5V171.5L138 203 83.44 171.5V108.5ZM83.44 108.5 138 140 192.56 108.5M138 140V203" strokeWidth="10" />
          <path
            d="M298 195V85H332A27.5 27.5 0 0 1 332 140H298M326 140 360 195M446.5 96.7A27.5 27.5 0 1 0 424 140A27.5 27.5 0 1 1 401.5 183.3M586.9 103.2A55 55 0 1 0 601 140H556"
            strokeWidth="16"
          />
        </g>
      </svg>
      <svg viewBox="0 54 600 172" preserveAspectRatio="xMaxYMid meet" {...layer}>
        <g textAnchor="end" fontSize="59" className="font-sans">
          <text x="596" y="131" className="fill-muted-foreground">Repository</text>
          <text x="596" y="197" className="fill-foreground font-medium">Secure Gateway</text>
        </g>
      </svg>
    </span>
  );
}
