/** En fazla `cap` öğe tutan halka tampon; dolunca en eskiyi atar. */
export class RingBuffer<T> {
  private buf: T[] = []
  constructor(readonly cap: number) {}

  push(item: T): void {
    this.buf.push(item)
    if (this.buf.length > this.cap) this.buf.splice(0, this.buf.length - this.cap)
  }
  clear(): void {
    this.buf = []
  }
  get size(): number {
    return this.buf.length
  }
  /** Eskiden yeniye anlık görüntü (kopya). */
  toArray(): T[] {
    return this.buf.slice()
  }
}

export const MAX_ROWS = 1000
