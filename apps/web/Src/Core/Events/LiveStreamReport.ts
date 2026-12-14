import { ApiClient, request } from '@/Core/Api/Client';

export type TLiveStreamVerdict = 'Reached' | 'Delayed';

export type TLiveStreamReport = (verdict: TLiveStreamVerdict) => void;

export const browserReport: TLiveStreamReport = (verdict) => {
  request(() => ApiClient.POST('/system/live-stream-report', { body: { Verdict: verdict } })).catch(() => undefined);
};
