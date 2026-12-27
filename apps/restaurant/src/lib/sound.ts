"use client";

// A short two-tone chime made with Web Audio, so there is no sound file to
// load. Browsers only allow audio after the user has interacted with the
// page, so the dashboard asks once ("Turn on sound").
let ctx: AudioContext | null = null;

export function enableSound(): boolean {
  try {
    ctx ??= new AudioContext();
    void ctx.resume();
    return true;
  } catch {
    return false;
  }
}

export function soundEnabled(): boolean {
  return ctx?.state === "running";
}

export function chime(): void {
  if (!ctx || ctx.state !== "running") return;
  const start = ctx.currentTime;
  for (const [i, freq] of [880, 1320, 880, 1320].entries()) {
    const osc = ctx.createOscillator();
    const gain = ctx.createGain();
    osc.type = "sine";
    osc.frequency.value = freq;
    const t = start + i * 0.18;
    gain.gain.setValueAtTime(0.0001, t);
    gain.gain.exponentialRampToValueAtTime(0.4, t + 0.02);
    gain.gain.exponentialRampToValueAtTime(0.0001, t + 0.16);
    osc.connect(gain).connect(ctx.destination);
    osc.start(t);
    osc.stop(t + 0.17);
  }
}
