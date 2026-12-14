import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { OPEN_WATCHDOG_MS, OrgEventsConnection, READY_WAIT_MS } from '@/Core/Events/OrgEventsConnection';
import { FakeEventSource } from '@/Core/Testing/FakeEventSource';

const ORG = '0198a000-0000-7000-8000-0000000000a1';

const make = () => {
  FakeEventSource.instances = [];
  const report = vi.fn();
  const connection = new OrgEventsConnection(ORG, (url) => new FakeEventSource(url) as unknown as EventSource, () => Promise.resolve(0), report);
  return { connection, report };
};

beforeEach(() => {
  vi.useFakeTimers();
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('visible');
});

afterEach(() => {
  vi.useRealTimers();
});

describe('the live stream report', () => {
  it('reports Reached once when the ready event comes after the stream opens', () => {
    const { connection, report } = make();
    connection.Start();
    FakeEventSource.latest().open();
    FakeEventSource.latest().emit('ready', {});
    vi.advanceTimersByTime(READY_WAIT_MS * 3);
    expect(report).toHaveBeenCalledExactlyOnceWith('Reached');
    connection.Stop();
  });

  it('reports Delayed when the stream is open and no ready event comes in time', () => {
    const { connection, report } = make();
    connection.Start();
    FakeEventSource.latest().open();
    vi.advanceTimersByTime(READY_WAIT_MS - 1);
    expect(report).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(report).toHaveBeenCalledExactlyOnceWith('Delayed');
    FakeEventSource.latest().emit('ready', {});
    expect(report).toHaveBeenCalledTimes(1);
    connection.Stop();
  });

  it('says nothing about an idle stream that stays quiet after the ready event', () => {
    const { connection, report } = make();
    connection.Start();
    FakeEventSource.latest().open();
    FakeEventSource.latest().emit('ready', {});
    vi.advanceTimersByTime(60 * READY_WAIT_MS);
    expect(report).toHaveBeenCalledTimes(1);
    connection.Stop();
  });

  it('says nothing when the stream never opens, which the open watchdog already handles', () => {
    const { connection, report } = make();
    connection.Start();
    vi.advanceTimersByTime(OPEN_WATCHDOG_MS + READY_WAIT_MS);
    expect(report).not.toHaveBeenCalled();
    connection.Stop();
  });

  it('says nothing when the connection drops before the wait ends, and reports once after a reconnect', () => {
    const { connection, report } = make();
    connection.Start();
    FakeEventSource.latest().open();
    FakeEventSource.latest().fail(true);
    vi.advanceTimersByTime(READY_WAIT_MS * 2);
    expect(report).not.toHaveBeenCalled();
    vi.advanceTimersByTime(OPEN_WATCHDOG_MS);
    FakeEventSource.latest().open();
    FakeEventSource.latest().emit('ready', {});
    FakeEventSource.latest().fail(true);
    vi.advanceTimersByTime(OPEN_WATCHDOG_MS * 3);
    FakeEventSource.latest().open();
    vi.advanceTimersByTime(READY_WAIT_MS * 2);
    expect(report).toHaveBeenCalledExactlyOnceWith('Reached');
    connection.Stop();
  });
});
