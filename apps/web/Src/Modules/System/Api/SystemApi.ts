import { ApiClient, request } from '@/Core/Api/Client';
import type { TCurrentFactor } from '@/Core/Auth/Factor';
import type { TDoctorReport, THealthStatus, TKeyringStatus, TMeta, TUpdateStatus } from '@/Modules/System/Types/SystemTypes';

export const getMeta = (): Promise<TMeta> => request(() => ApiClient.GET('/meta'));

export const getReadiness = (): Promise<THealthStatus> =>
  request(() => ApiClient.GET('/health/ready'), { acceptFailureData: true });

export const getDoctor = (): Promise<TDoctorReport> => request(() => ApiClient.GET('/system/doctor'));

export const getKeyringStatus = (): Promise<TKeyringStatus> => request(() => ApiClient.GET('/system/keys'));

export const getUpdates = (): Promise<TUpdateStatus> => request(() => ApiClient.GET('/system/updates'));

export const checkUpdates = (): Promise<TUpdateStatus> => request(() => ApiClient.POST('/system/updates/check'));

export const applyUpdate = (version: string, factor: TCurrentFactor): Promise<TUpdateStatus> =>
  request(() => ApiClient.POST('/system/updates/apply', { body: { Version: version, CurrentFactor: factor } }));
