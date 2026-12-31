// A value that changes over time and that others follow, such as the views.

/** A value that changes over time. */
export class Changing<T> {
  readonly #followers = new Set<() => void>();
  #value: T;

  constructor(value: T) {
    this.#value = value;
  }

  /** Returns the value as it is now. */
  readonly now = (): T => this.#value;

  /** Changes the value and tells everybody who follows it. */
  set(value: T): void {
    this.#value = value;
    for (const follower of [...this.#followers]) {
      follower();
    }
  }

  /** Calls a function after every change, until the returned function is called. */
  readonly follow = (follower: () => void): (() => void) => {
    this.#followers.add(follower);
    return () => {
      this.#followers.delete(follower);
    };
  };
}
