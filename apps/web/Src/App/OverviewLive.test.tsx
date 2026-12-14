import { configure, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it } from 'vitest';

import { mount } from '@/App/NotificationsHarness';
import { FakeEventSource, installFakeEventSource } from '@/Core/Testing/FakeEventSource';
import { ORG_ID } from '@/Core/Testing/Fetch';
import { findPage } from '@/Core/Testing/Pages';
import { Ar } from '@/I18n/Locales/Ar';
import { overviewKey } from '@/Modules/Overview/Hooks/useOverview';

configure({ asyncUtilTimeout: 5000 });

const stream = (): FakeEventSource => {
  const found = [...FakeEventSource.instances].reverse().find((source) => source.url.endsWith('/events'));
  if (found === undefined) throw new Error('the shell opened no organization stream');
  return found;
};

const overviewCalls = (view: ReturnType<typeof mount>): number =>
  view.calls.filter((call) => call.method === 'GET' && new URL(call.url).pathname.endsWith('/overview')).length;

const SNAPSHOT = {
  Jobs: { Running: 9, Queued: 0, QueuedNoRunner: 0, FailedLast24h: 0 },
  Runners: { Online: 1, Offline: 0, Paused: 0 },
  Approvals: { Pending: 0 },
  Deployments: { Running: 0, FailedLast24h: 0, RollbackFailed: 0, Pending: 0 },
};

describe('the live overview', () => {
  beforeEach(installFakeEventSource);

  it('applies the snapshot an overview event carries and does not fetch the overview again', async () => {
    const view = mount('/');
    await findPage(Ar['home.title']);
    stream().open();
    await waitFor(() => {
      expect(view.client.getQueryData(overviewKey(ORG_ID))).toBeDefined();
    });
    const before = overviewCalls(view);

    stream().emit('change', { Seq: 1, Type: 'overview.changed', At: '2026-11-08T10:00:00Z', Overview: SNAPSHOT }, '1-1');

    await waitFor(() => {
      expect(view.client.getQueryData(overviewKey(ORG_ID))).toEqual(SNAPSHOT);
    });
    await new Promise((resolve) => setTimeout(resolve, 600));
    expect(overviewCalls(view)).toBe(before);
  });

  it('fetches the overview when the event carries no snapshot, as it does after a reset', async () => {
    const view = mount('/');
    await findPage(Ar['home.title']);
    stream().open();
    await waitFor(() => {
      expect(view.client.getQueryData(overviewKey(ORG_ID))).toBeDefined();
    });
    const before = overviewCalls(view);

    stream().emit('change', { Seq: 1, Type: 'overview.changed', At: '2026-11-08T10:00:00Z' }, '1-1');
    await waitFor(() => {
      expect(overviewCalls(view)).toBe(before + 1);
    });

    stream().emit('reset', { Epoch: 5 });
    await waitFor(() => {
      expect(overviewCalls(view)).toBe(before + 2);
    });
  });

  it('never applies a snapshot that came with another kind of event', async () => {
    const view = mount('/');
    await findPage(Ar['home.title']);
    stream().open();
    await waitFor(() => {
      expect(view.client.getQueryData(overviewKey(ORG_ID))).toBeDefined();
    });
    stream().emit('change', { Seq: 1, Type: 'deployment.finished', At: '2026-11-08T10:00:00Z', Overview: SNAPSHOT }, '1-1');
    await new Promise((resolve) => setTimeout(resolve, 600));
    expect(view.client.getQueryData(overviewKey(ORG_ID))).not.toEqual(SNAPSHOT);
  });
});
