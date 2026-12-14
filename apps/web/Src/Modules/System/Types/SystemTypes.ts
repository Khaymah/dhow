import type { components } from '@/Core/Api/Schema';
import type { TIconName } from '@/Core/Ui/Icons';

export type TKeyringStatus = components['schemas']['KeyringStatus'];
export type TMeta = components['schemas']['Meta'];
export type THealthStatus = components['schemas']['HealthStatus'];
export type THealthCheck = components['schemas']['HealthCheck'];
export type TCheckName = THealthCheck['Name'];
export type TServerBuild = components['schemas']['ServerBuild'];
export type TDoctorReport = components['schemas']['DoctorReport'];
export type TDoctorCheck = components['schemas']['DoctorCheck'];
export type TDoctorStatus = components['schemas']['DoctorStatus'];

export const CHECK_NAMES = ['database', 'migrations', 'log_partitions', 'settings', 'keyring'] as const satisfies readonly TCheckName[];

export const CHECK_ICONS: Record<TCheckName, TIconName> = {
  database: 'server',
  migrations: 'layers',
  log_partitions: 'file',
  settings: 'settings',
  keyring: 'key',
};

export const isCheckName = (value: unknown): value is TCheckName => CHECK_NAMES.some((name) => name === value);

export type TUpdateStatus = components['schemas']['UpdateStatus'];
export type TUpdateRelease = components['schemas']['UpdateRelease'];
export type TUpdateApply = components['schemas']['UpdateApply'];
export type TUpdateImage = components['schemas']['UpdateImage'];
export type TApplyState = TUpdateApply['State'];
