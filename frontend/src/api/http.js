import axios from 'axios'
import { load } from '@/utils/storage'
import { pasangOffline } from './offline'

export const http = axios.create({ baseURL: '/api' })
pasangOffline(http, axios.getAdapter(axios.defaults.adapter)) // HP kasir: jaringan gagal -> dijawab lokal (api/offline.js)

http.interceptors.request.use((cfg) => {
  const token = load('token', '')
  if (token) cfg.headers.Authorization = `Bearer ${token}`
  const printer = load('printerKasirLokal', null) // printer kasir milik perangkat ini (Pengaturan)
  if (printer) cfg.headers['X-Printer-Kasir'] = printer
  return cfg
})

http.interceptors.response.use(
  (res) => res,
  (err) => {
    if (err.response?.status === 401 && !err.config.url.includes('/auth/login')) {
      window.dispatchEvent(new Event('auth:expired'))
    }
    return Promise.reject(err)
  },
)

const data = (res) => res.data.data

export const get = (url, config) => http.get(url, config).then(data)
export const post = (url, body) => http.post(url, body).then(data)
export const put = (url, body) => http.put(url, body).then(data)
export const del = (url) => http.delete(url).then(data)

// error lokal (bukan dari axios) membawa pesannya sendiri, misal logo kebesaran
export const errMsg = (e) => e.response?.data?.message || (!e.isAxiosError && e.message) || 'Tidak bisa terhubung ke server'
