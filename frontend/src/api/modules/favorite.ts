import { request } from '../client'
import type { FavoriteItem } from '../../types/models'

export const favoriteApi = {
  list: () => request<FavoriteItem[]>('/api/favorites'),
  toggle: (carId: number | string) =>
    request<{ favorited: boolean }>(`/api/favorites/${carId}`, { method: 'POST' }),
  status: (carId: number | string) =>
    request<{ favorited: boolean }>(`/api/favorites/${carId}/status`)
}
