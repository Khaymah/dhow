import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { envelope, ORG_ID, stubFetch } from '@/Core/Testing/Fetch';
import { JOB_ID } from '@/Core/Testing/JobsBackend';
import { installLayout } from '@/Core/Testing/Layout';
import { renderWithProviders } from '@/Core/Testing/Render';
import { Ar } from '@/I18n/Locales/Ar';
import { LogViewer } from '@/Modules/Jobs/Components/LogViewer';
import { appendChunks, EMPTY_LOG } from '@/Modules/Jobs/Types/LogBuffer';

let restoreLayout: () => void = () => undefined;

beforeEach(() => {
  restoreLayout = installLayout();
});

afterEach(() => {
  restoreLayout();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

const mount = () =>
  renderWithProviders(
    <LogViewer
      organizationId={ORG_ID}
      jobId={JOB_ID}
      attempt={1}
      stepNames={['install']}
      buffer={appendChunks(EMPTY_LOG, [{ Seq: 1, Stream: 'stdout', StepIndex: 0, CreatedAt: '2026-11-07T10:00:00Z', Text: 'line\n' }])}
      done
      hasOlder={false}
      loadingOlder={false}
      olderFailed={false}
      loadOlder={() => Promise.resolve()}
    />,
  );

describe('downloading the log of an attempt', () => {
  it('asks for a file, waits until it is ready and then downloads it from its link', async () => {
    const exportId = '0198a000-0000-7000-8000-0000000000e1';
    const base = `/api/v1/organizations/${ORG_ID}/jobs/${JOB_ID}/logs/exports`;
    let polls = 0;
    const { calls } = stubFetch((request) => {
      const path = new URL(request.url).pathname;
      if (request.method === 'POST' && path === base) {
        return envelope({ Success: true, Data: { Id: exportId, Attempt: 1, State: 'preparing' } }, 202);
      }
      polls += 1;
      return envelope({ Success: true, Data: { Id: exportId, Attempt: 1, State: polls < 2 ? 'preparing' : 'ready', Bytes: 9 } });
    });
    const saved: string[] = [];
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
      saved.push(this.getAttribute('href') ?? '');
    });
    mount();
    fireEvent.click(screen.getByRole('button', { name: Ar['jobs.log.download'] }));
    expect(await screen.findByRole('button', { name: Ar['jobs.log.download.preparing'] })).toBeDisabled();
    await waitFor(
      () => {
        expect(saved).toEqual([`${base}/${exportId}/file`]);
      },
      { timeout: 4000 },
    );
    expect(calls.some((call) => call.url.includes('/logs/raw'))).toBe(false);
    expect(await screen.findByRole('button', { name: Ar['jobs.log.download'] })).toBeEnabled();
    click.mockRestore();
  });

  it('says so when the file cannot be prepared and lets the user try again', async () => {
    stubFetch(() => envelope({ Success: true, Data: { Id: 'x', Attempt: 1, State: 'failed' } }, 202));
    const click = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => undefined);
    mount();
    fireEvent.click(screen.getByRole('button', { name: Ar['jobs.log.download'] }));
    expect(await screen.findByRole('alert')).toHaveTextContent(Ar['jobs.log.download.failed']);
    expect(click).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: Ar['jobs.log.download'] })).toBeEnabled();
    click.mockRestore();
  });
});
