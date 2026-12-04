import { useMutation, useQuery, useQueryClient, type UseMutationResult, type UseQueryResult } from '@tanstack/react-query';

import type { ApiError } from '@/Core/Api/ApiError';
import type { TCurrentFactor } from '@/Core/Auth/Factor';
import { applyUpdate, checkUpdates, getUpdates } from '@/Modules/System/Api/SystemApi';
import type { TUpdateStatus } from '@/Modules/System/Types/SystemTypes';

export const UPDATES_QUERY_KEY = ['system', 'updates'] as const;

export const UPDATE_POLL_MS = 4000;

export const useUpdates = (): UseQueryResult<TUpdateStatus, ApiError> =>
  useQuery<TUpdateStatus, ApiError>({
    queryKey: UPDATES_QUERY_KEY,
    queryFn: getUpdates,
    refetchInterval: (query) => {
      const state = query.state.data?.Apply.State;
      return state === 'pending' || state === 'running' ? UPDATE_POLL_MS : false;
    },
  });

export const useCheckUpdates = (): UseMutationResult<TUpdateStatus, ApiError, void> => {
  const client = useQueryClient();
  return useMutation<TUpdateStatus, ApiError>({
    mutationFn: checkUpdates,
    onSuccess: (status) => {
      client.setQueryData(UPDATES_QUERY_KEY, status);
    },
  });
};

export const useApplyUpdate = (): ((version: string, factor: TCurrentFactor) => Promise<TUpdateStatus>) => {
  const client = useQueryClient();
  return async (version, factor) => {
    const status = await applyUpdate(version, factor);
    client.setQueryData(UPDATES_QUERY_KEY, status);
    return status;
  };
};
