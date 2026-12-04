import { useMutation, useQuery, useQueryClient, type UseMutationResult, type UseQueryResult } from '@tanstack/react-query';

import type { ApiError } from '@/Core/Api/ApiError';
import { checkUpdates, getUpdates } from '@/Modules/System/Api/SystemApi';
import type { TUpdateStatus } from '@/Modules/System/Types/SystemTypes';

export const UPDATES_QUERY_KEY = ['system', 'updates'] as const;

export const useUpdates = (): UseQueryResult<TUpdateStatus, ApiError> =>
  useQuery<TUpdateStatus, ApiError>({ queryKey: UPDATES_QUERY_KEY, queryFn: getUpdates });

export const useCheckUpdates = (): UseMutationResult<TUpdateStatus, ApiError, void> => {
  const client = useQueryClient();
  return useMutation<TUpdateStatus, ApiError>({
    mutationFn: checkUpdates,
    onSuccess: (status) => {
      client.setQueryData(UPDATES_QUERY_KEY, status);
    },
  });
};
