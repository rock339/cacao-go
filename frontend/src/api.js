import axios from 'axios'

const TIMEOUT_MS = 15000

const client = axios.create({ timeout: TIMEOUT_MS })

export class ApiError extends Error {
  constructor(message, status, code = 'api') {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
  }
}

export async function post(path, data = {}) {
  try {
    const response = await client.post(path, data)
    const payload = response.data
    if (!payload || payload.status !== 0) {
      throw new ApiError(payload?.msg || 'Request failed', payload?.status, 'api')
    }
    return payload.data
  } catch (err) {
    if (err instanceof ApiError) throw err
    if (err?.code === 'ECONNABORTED' || err?.code === 'ETIMEDOUT') {
      throw new ApiError('Request timed out', 0, 'timeout')
    }
    if (!err?.response) {
      throw new ApiError('Network Error', 0, 'network')
    }
    throw new ApiError('Request failed', err.response.status, 'http')
  }
}
