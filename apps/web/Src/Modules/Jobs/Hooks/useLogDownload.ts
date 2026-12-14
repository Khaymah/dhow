import { useCallback, useEffect, useRef, useState } from 'react';

import { createJobLogExport, getJobLogExport, jobLogExportFileUrl, type TJobLogExport } from '@/Modules/Jobs/Api/JobsApi';

export const EXPORT_POLL_MS = 700;
export const EXPORT_MAX_POLLS = 1300;

export type TLogDownloadState = 'idle' | 'preparing' | 'failed';

const pause = (ms: number): Promise<void> =>
  new Promise((resolve) => {
    setTimeout(resolve, ms);
  });

const saveFile = (url: string): void => {
  const link = document.createElement('a');
  link.href = url;
  link.download = '';
  link.rel = 'noopener';
  document.body.append(link);
  link.click();
  link.remove();
};

export interface ILogDownload {
  State: TLogDownloadState;
  Start: () => Promise<void>;
}

export const useLogDownload = (organizationId: string, jobId: string, attempt: number): ILogDownload => {
  const [State, setState] = useState<TLogDownloadState>('idle');
  const mounted = useRef(true);
  const running = useRef(false);

  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);

  const Start = useCallback(async () => {
    if (running.current) return;
    running.current = true;
    setState('preparing');
    try {
      let current: TJobLogExport = await createJobLogExport(organizationId, jobId, attempt);
      for (let polls = 0; current.State === 'preparing' && polls < EXPORT_MAX_POLLS && mounted.current; polls += 1) {
        await pause(EXPORT_POLL_MS);
        current = await getJobLogExport(organizationId, jobId, current.Id);
      }
      if (!mounted.current) return;
      if (current.State === 'ready') {
        saveFile(jobLogExportFileUrl(organizationId, jobId, current.Id));
        setState('idle');
      } else {
        setState('failed');
      }
    } catch {
      if (mounted.current) setState('failed');
    } finally {
      running.current = false;
    }
  }, [organizationId, jobId, attempt]);

  return { State, Start };
};
