import type {
  cdnservicev1_CdnAnnouncement as UserAnnouncement,
  cdnservicev1_CdnMessage as UserMessage,
  cdnservicev1_MessageType as UserMessageType,
  cdnservicev1_CdnNotificationSubscription as UserSubscription,
} from '@cdn/api/user';

import type { PaginationQuery } from '#/transport/rest/pagination';

import { useMutation, useQuery } from '@tanstack/vue-query';

import { userApi } from '#/api/client';
import { useUserAuth } from '#/stores/auth';

export type {
  UserAnnouncement,
  UserMessage,
  UserMessageType,
  UserSubscription,
};
export { PaginationQuery } from '#/transport/rest/pagination';
export function fetchUserAnnouncements(query: PaginationQuery) {
  return userApi.announcementService.List(query.toRawParams());
}
export function fetchUserMessages(query: PaginationQuery) {
  return userApi.customerMessageService.List(query.toRawParams());
}
export function useUserMessage(id: string) {
  return useQuery({
    queryKey: ['userMessage', id],
    queryFn: () => userApi.customerMessageService.Get({ id }),
    retry: false,
    refetchOnWindowFocus: false,
  });
}
export function useMarkUserMessage() {
  return useMutation({
    mutationFn: (id: string) => userApi.customerMessageService.MarkRead({ id }),
  });
}
export function useMarkAllUserMessages() {
  return useMutation({
    mutationFn: () => userApi.customerMessageService.MarkAllRead({}),
  });
}
export function useSubscriptions() {
  return useQuery({
    queryKey: ['userSubscriptions'],
    queryFn: () => userApi.notificationSubscriptionService.List({}),
    retry: false,
    refetchOnWindowFocus: false,
  });
}
export async function saveUserSubscription(
  previous: UserSubscription,
  values: Partial<Pick<UserSubscription, 'emailEnabled' | 'smsEnabled'>>,
) {
  const auth = useUserAuth();
  const version = auth.sessionVersion;
  const result = await userApi.notificationSubscriptionService.Update({
    messageType: previous.messageType,
    revision: previous.revision,
    data: values as UserSubscription,
    updateMask: Object.keys(values).join(','),
  });
  if (version !== auth.sessionVersion) throw new Error('SESSION_CHANGED');
  return result;
}
