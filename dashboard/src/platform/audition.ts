// Positions are seconds on the original recording. Never scale one take to fit another.
export function auditionRange(duration: number, other: number | undefined, start: number, end: number) {
  const limit = other === undefined ? duration : Math.min(duration, other)
  const stop = Math.min(end, limit)
  return { limit, stop, valid: Number.isFinite(start) && start >= 0 && Number.isFinite(end) && stop > start }
}

export function resumePosition(position: number, duration: number, loop?: { start: number; stop: number }) {
  if (loop && (position < loop.start || position >= loop.stop)) return loop.start
  return position >= duration ? Math.max(0, duration - 0.15) : Math.max(0, position)
}
