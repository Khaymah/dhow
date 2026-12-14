import { useQuery } from '@tanstack/react-query';
import { useState } from 'react';

import { getKeyringStatus } from '@/Modules/System/Api/SystemApi';

export const KEYRING_QUERY_KEY = ['system', 'keys'] as const;
export const KEY_ROTATION_SEEN_KEY = 'dhow.keyRotationSeen';

const readSeen = (): string | null => {
  try {
    return window.localStorage.getItem(KEY_ROTATION_SEEN_KEY);
  } catch {
    return null;
  }
};

const writeSeen = (value: string): void => {
  try {
    window.localStorage.setItem(KEY_ROTATION_SEEN_KEY, value);
  } catch {
    return;
  }
};

export interface IKeyRotationNotice {
  visible: boolean;
  Dismiss: () => void;
}

export const useKeyRotationNotice = (): IKeyRotationNotice => {
  const [seen, setSeen] = useState<string | null>(readSeen);
  const keyring = useQuery({ queryKey: KEYRING_QUERY_KEY, queryFn: getKeyringStatus, retry: false, staleTime: Number.POSITIVE_INFINITY });
  const rotatedAt = keyring.data?.RotatedAt;

  return {
    visible: rotatedAt !== undefined && rotatedAt !== seen,
    Dismiss: () => {
      if (rotatedAt === undefined) return;
      writeSeen(rotatedAt);
      setSeen(rotatedAt);
    },
  };
};
