import api from '../lib/api'

/**
 * Clean service layer separating backend clinical API requests from UI components.
 */
export const clinicApi = {
  async listPatients(tenant, search = '') {
    const params = search ? { search } : {}
    const res = await api.get(`/t/${tenant}/admin/patients`, { params })
    return Array.isArray(res.data) ? res.data : []
  },

  async createPatient(tenant, payload) {
    const res = await api.post(`/t/${tenant}/admin/patients`, payload)
    return res.data
  },

  async updatePatient(tenant, id, payload) {
    const res = await api.patch(`/t/${tenant}/admin/patients/${id}`, payload)
    return res.data
  },

  async listChatwootSessions(tenant) {
    const res = await api.get(`/t/${tenant}/admin/integrations/chatwoot/sessions`)
    return Array.isArray(res.data) ? res.data : []
  },

  async resumeAISession(tenant, sessionId) {
    const res = await api.post(`/t/${tenant}/admin/integrations/chatwoot/sessions/${sessionId}/resume-ai`)
    return res.data
  },

  async handoverSession(tenant, sessionId, reason = 'Manual agent takeover') {
    const res = await api.post(`/t/${tenant}/admin/integrations/chatwoot/sessions/${sessionId}/handover`, {
      reason,
    })
    return res.data
  },

  async getAvailability(tenant, { doctorId, date }) {
    const params = {}
    if (doctorId) params.doctor_id = doctorId
    if (date) params.date = date
    const res = await api.get(`/t/${tenant}/availability`, { params })
    return res.data
  },

  async updateAppointmentStatus(tenant, appointmentId, payload) {
    const res = await api.put(`/t/${tenant}/admin/appointments/${appointmentId}`, payload)
    return res.data
  },
}
