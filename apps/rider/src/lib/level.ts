import type { Level, LevelGoal, RiderLevel } from "@fd/api-client";

export interface GoalRow {
  key: "trips" | "rating" | "acceptance" | "completion";
  /** Undefined: too little to judge yet, which counts as met. */
  value: number | undefined;
  target: number;
  met: boolean;
}

const RANK: Record<Level, number> = { bronze: 0, silver: 1, gold: 2 };

/** The level whose targets the screen shows: the next one up, or gold itself at the top. */
export function aimFor(level: Level): "silver" | "gold" {
  return level === "bronze" ? "silver" : "gold";
}

/** The four targets of a level next to the rider's own numbers. */
export function goalRows(stats: RiderLevel["stats"], goal: LevelGoal): GoalRow[] {
  const row = (key: GoalRow["key"], value: number | undefined, target: number): GoalRow => ({
    key,
    value,
    target,
    met: value === undefined || value >= target,
  });
  return [
    row("trips", stats.trips, goal.trips),
    row("rating", stats.rating, goal.rating),
    row("acceptance", stats.acceptance_pct, goal.acceptance_pct),
    row("completion", stats.completion_pct, goal.completion_pct),
  ];
}

/** Today's numbers earn a lower level, so Monday would bring it down. */
export function mayDrop(l: Pick<RiderLevel, "level" | "heading">): boolean {
  return RANK[l.heading] < RANK[l.level];
}
