import { useEffect, useState, useSyncExternalStore } from 'react';
import { ApiError } from './errors';

export type RoundState<T> = {
  readonly target: string;
  readonly data?: T;
  readonly error?: Error;
  readonly running: boolean;
  readonly fresh: boolean;
  readonly confirmed: boolean;
  readonly updatedAt?: number;
};

export type RoundInput<T> = {
  target: string;
  signal: string;
  visible: boolean;
  refresh?: number;
  run: (signal: AbortSignal, previous: T | undefined) => Promise<T>;
};

type ActiveRound = {
  target: string;
  demand: string;
  controller: AbortController;
};

const demandKey = (signal: string, refresh: number, manual: number) => JSON.stringify([signal, refresh, manual]);

export function emptyRound<T>(target = ''): RoundState<T> {
  return { target, running: false, fresh: false, confirmed: false };
}

/** Shared non-aborting round reader: one in-flight round per target, at most one
 * follow-up round after bursts of signals or explicit reloads, aborting only on
 * target change, hide, or consumer unmount. */
export class RoundReader<T> {
  private state: RoundState<T> = emptyRound<T>();
  private listeners = new Set<() => void>();
  private active?: ActiveRound;
  private runFn?: (signal: AbortSignal, previous: T | undefined) => Promise<T>;
  private visible = false;
  private signal = '';
  private refresh = 0;
  private manual = 0;
  private wantedDemand = '';
  private confirmedDemand?: string;
  private failedDemand?: string;
  private again = false;

  subscribe = (listener: () => void) => {
    this.listeners.add(listener);
    return () => { this.listeners.delete(listener); };
  };
  getSnapshot = () => this.state;

  project(target: string, signal: string, refresh = 0): RoundState<T> {
    if (this.state.target !== target) return emptyRound<T>(target);
    const demand = demandKey(signal, refresh, this.manual);
    const fresh = !this.active && !this.state.error && this.confirmedDemand === demand && !this.again;
    return this.state.fresh === fresh ? this.state : { ...this.state, fresh };
  }

  update(change: (data: T | undefined) => T | undefined) {
    const data = change(this.state.data);
    if (data !== this.state.data) this.publish({ ...this.state, data });
  }

  reload = () => {
    this.manual++;
    this.wantedDemand = demandKey(this.signal, this.refresh, this.manual);
    this.confirmedDemand = undefined;
    this.failedDemand = undefined;
    if (!this.visible || !this.state.target || !this.runFn) {
      if (this.state.fresh) this.publish({ ...this.state, fresh: false });
      return;
    }
    if (this.active) {
      this.again = true;
      if (this.state.fresh) this.publish({ ...this.state, fresh: false });
      return;
    }
    this.start();
  };

  sync(input: RoundInput<T>) {
    const refresh = input.refresh ?? 0;
    this.runFn = input.run;
    const targetChanged = input.target !== this.state.target;
    if (targetChanged) this.resetTarget(input.target);
    this.signal = input.signal;
    this.refresh = refresh;
    this.visible = input.visible;
    const demand = demandKey(input.signal, refresh, this.manual);
    this.wantedDemand = demand;
    if (this.confirmedDemand !== demand) this.confirmedDemand = undefined;
    if (this.failedDemand !== demand) this.failedDemand = undefined;
    if (!input.visible || !input.target) {
      this.hide(targetChanged, demand);
      return;
    }
    if (this.active) {
      if (this.active.demand !== demand) {
        this.again = true;
        if (this.state.fresh) this.publish({ ...this.state, fresh: false });
      }
      return;
    }
    if (this.confirmedDemand === demand || this.failedDemand === demand) {
      if (targetChanged) this.publish(this.state);
      return;
    }
    this.start();
  }

  pause() {
    this.visible = false;
    this.abortActive();
    this.failedDemand = undefined;
    this.again = false;
    if (this.state.running) this.publish({ ...this.state, running: false });
  }

  private resetTarget(target: string) {
    this.abortActive();
    this.manual = 0;
    this.confirmedDemand = undefined;
    this.failedDemand = undefined;
    this.again = false;
    this.state = emptyRound<T>(target);
  }

  private hide(targetChanged: boolean, demand: string) {
    this.abortActive();
    this.failedDemand = undefined;
    this.again = false;
    const fresh = !this.state.error && this.confirmedDemand === demand;
    if (targetChanged || this.state.running || this.state.fresh !== fresh) {
      this.publish({ ...this.state, running: false, fresh });
    }
  }

  private abortActive() {
    const current = this.active;
    this.active = undefined;
    current?.controller.abort();
  }

  private owns(round: ActiveRound): boolean {
    return this.active === round && !round.controller.signal.aborted && this.visible && this.state.target === round.target;
  }

  private start() {
    const target = this.state.target, demand = this.wantedDemand, run = this.runFn;
    if (!target || !run || !this.visible) return;
    const controller = new AbortController();
    const round: ActiveRound = { target, demand, controller };
    this.active = round;
    this.confirmedDemand = undefined;
    this.failedDemand = undefined;
    this.again = false;
    this.publish({ ...this.state, running: true, fresh: false, error: undefined });
    let promise: Promise<T>;
    try { promise = run(controller.signal, this.state.data); }
    catch (error) { promise = Promise.reject(error); }
    void promise.then(
      data => this.finish(round, data),
      error => this.fail(round, error),
    );
  }

  private finish(round: ActiveRound, data: T) {
    if (!this.owns(round)) return;
    this.active = undefined;
    this.failedDemand = undefined;
    const followUp = this.again || this.wantedDemand !== round.demand;
    this.confirmedDemand = followUp ? undefined : round.demand;
    this.state = {
      target: round.target,
      data,
      error: undefined,
      running: false,
      fresh: !followUp,
      confirmed: true,
      updatedAt: Date.now(),
    };
    if (followUp) { this.start(); return; }
    this.publish(this.state);
  }

  private fail(round: ActiveRound, error: unknown) {
    if (!this.owns(round)) return;
    this.active = undefined;
    this.confirmedDemand = undefined;
    const followUp = this.again || this.wantedDemand !== round.demand;
    const cancelled = error instanceof ApiError && error.kind === 'cancelled';
    const failure = cancelled ? undefined : error instanceof Error ? error : new Error(String(error));
    this.failedDemand = followUp ? undefined : round.demand;
    this.state = {
      ...this.state,
      running: false,
      fresh: false,
      confirmed: cancelled ? this.state.confirmed : false,
      error: failure,
    };
    if (followUp) { this.start(); return; }
    this.publish(this.state);
  }

  private publish(state: RoundState<T>) {
    this.state = state;
    this.listeners.forEach(listener => listener());
  }
}

export function useRoundRead<T>(input: RoundInput<T>): RoundState<T> & { reload: () => void } {
  const [reader] = useState(() => new RoundReader<T>());
  const { target, signal, visible, refresh = 0, run } = input;
  useEffect(() => {
    reader.sync({ target, signal, visible, refresh, run });
  }, [reader, target, signal, visible, refresh, run]);
  useEffect(() => () => reader.pause(), [reader]);
  useSyncExternalStore(reader.subscribe, reader.getSnapshot, reader.getSnapshot);
  return { ...reader.project(target, signal, refresh), reload: reader.reload };
}
