import type { UserSubscription } from './system';

type Flags = Pick<UserSubscription, 'emailEnabled' | 'smsEnabled'>;
type State = {
  desired: Flags;
  error?: unknown;
  pending?: Promise<void>;
  server: UserSubscription;
};
export class SubscriptionController {
  private active = true;
  private states = new Map<string, State>();
  constructor(
    private save: (
      previous: UserSubscription,
      values: Partial<Flags>,
    ) => Promise<UserSubscription>,
    private publish: (
      rows: UserSubscription[],
      busy: Record<string, boolean>,
      errors: Record<string, unknown>,
    ) => void,
  ) {}
  private flush(state: State): Promise<void> {
    if (state.pending) return state.pending;
    state.error = undefined;
    const run = async () => {
      while (this.active) {
        const changes = Object.fromEntries(
          (['emailEnabled', 'smsEnabled'] as const)
            .filter((key) => !!state.server[key] !== !!state.desired[key])
            .map((key) => [key, state.desired[key]]),
        );
        if (Object.keys(changes).length === 0) return;
        const result = await this.save(state.server, changes);
        if (!this.active) return;
        state.server = result;
        this.notify();
      }
    };
    state.pending = run()
      .catch((error) => {
        if (this.active) state.error = error;
        throw error;
      })
      .finally(() => {
        state.pending = undefined;
        this.notify();
      });
    this.notify();
    return state.pending;
  }
  private notify() {
    if (!this.active) return;
    this.publish(
      [...this.states.values()].map((s) => ({ ...s.server, ...s.desired })),
      Object.fromEntries(
        [...this.states].map(([key, s]) => [key, !!s.pending]),
      ),
      Object.fromEntries([...this.states].map(([key, s]) => [key, s.error])),
    );
  }
  change(type: string, key: keyof Flags, value: boolean) {
    const state = this.states.get(type);
    if (!state) return Promise.reject(new Error('INVALID_MESSAGE_TYPE'));
    state.desired[key] = value;
    this.notify();
    return this.flush(state);
  }
  dispose() {
    this.active = false;
    this.states.clear();
  }
  load(rows: UserSubscription[], preserve = false) {
    if (!this.active) return;
    for (const row of rows) {
      if (!row.messageType) continue;
      const previous = this.states.get(row.messageType);
      if (previous?.pending) continue;
      const dirty =
        previous &&
        (previous.error ||
          !!previous.desired.emailEnabled !== !!previous.server.emailEnabled ||
          !!previous.desired.smsEnabled !== !!previous.server.smsEnabled);
      this.states.set(row.messageType, {
        server: row,
        desired:
          preserve && previous && dirty
            ? previous.desired
            : {
                emailEnabled: !!row.emailEnabled,
                smsEnabled: !!row.smsEnabled,
              },
      });
    }
    this.notify();
  }
  retry(type: string) {
    const state = this.states.get(type);
    return state
      ? this.flush(state)
      : Promise.reject(new Error('INVALID_MESSAGE_TYPE'));
  }
}
