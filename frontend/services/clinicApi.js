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

  async getPatientRecords(tenant, patientId) {
    const res = await api.get(`/t/${tenant}/admin/patients/${patientId}/records`)
    return res.data
  },

  async createPatientAllergy(tenant, patientId, payload) {
    const res = await api.post(`/t/${tenant}/admin/patients/${patientId}/allergies`, payload)
    return res.data
  },

  async updatePatientAllergy(tenant, patientId, allergyId, payload) {
    const res = await api.patch(`/t/${tenant}/admin/patients/${patientId}/allergies/${allergyId}`, payload)
    return res.data
  },

  async deletePatientAllergy(tenant, patientId, allergyId) {
    const res = await api.delete(`/t/${tenant}/admin/patients/${patientId}/allergies/${allergyId}`)
    return res.data
  },

  async createPatientPrescription(tenant, patientId, payload) {
    const res = await api.post(`/t/${tenant}/admin/patients/${patientId}/prescriptions`, payload)
    return res.data
  },

  async listVisits(tenant, params = {}) {
    const res = await api.get(`/t/${tenant}/admin/visits`, { params })
    return Array.isArray(res.data) ? res.data : []
  },

  async createVisit(tenant, payload) {
    const res = await api.post(`/t/${tenant}/admin/visits`, payload)
    return res.data
  },

  async updateVisit(tenant, visitId, payload) {
    const res = await api.patch(`/t/${tenant}/admin/visits/${visitId}`, payload)
    return res.data
  },

  async listDoctorTimeOff(tenant, doctorId) {
    const res = await api.get(`/t/${tenant}/admin/doctors/${doctorId}/time-off`)
    return Array.isArray(res.data) ? res.data : []
  },

  async createDoctorTimeOff(tenant, doctorId, payload) {
    const res = await api.post(`/t/${tenant}/admin/doctors/${doctorId}/time-off`, payload)
    return res.data
  },

  async deleteDoctorTimeOff(tenant, doctorId, offId) {
    const res = await api.delete(`/t/${tenant}/admin/doctors/${doctorId}/time-off/${offId}`)
    return res.data
  },

  async listChatwootSessions(tenant) {
    const res = await api.get(`/t/${tenant}/admin/integrations/chatwoot/sessions`)
    return Array.isArray(res.data) ? res.data : []
  },

  async listChatwootMessages(tenant, sessionId) {
    const res = await api.get(`/t/${tenant}/admin/integrations/chatwoot/sessions/${sessionId}/messages`)
    return Array.isArray(res.data) ? res.data : []
  },

  async replyChatwootSession(tenant, sessionId, text) {
    const res = await api.post(`/t/${tenant}/admin/integrations/chatwoot/sessions/${sessionId}/reply`, {
      text,
    })
    return res.data
  },

  async markChatwootSessionRead(tenant, sessionId) {
    const res = await api.post(`/t/${tenant}/admin/integrations/chatwoot/sessions/${sessionId}/read`)
    return res.data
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

  async getAnalyticsSummary(tenant, range = '30d') {
    const res = await api.get(`/t/${tenant}/admin/analytics/summary`, { params: { range } })
    return res.data
  },

  async listPatientFlow(tenant, params = {}) {
    const res = await api.get(`/t/${tenant}/admin/patient-flow`, { params })
    return res.data
  },

  async createPatientFlow(tenant, payload) {
    const res = await api.post(`/t/${tenant}/admin/patient-flow`, payload)
    return res.data
  },

  async movePatientFlow(tenant, flowId, payload) {
    const res = await api.patch(`/t/${tenant}/admin/patient-flow/${flowId}/move`, payload)
    return res.data
  },

  async getPatientFlowEvents(tenant, flowId) {
    const res = await api.get(`/t/${tenant}/admin/patient-flow/${flowId}/events`)
    return Array.isArray(res.data) ? res.data : []
  },

  async getMyGoogleCalendarStatus(tenant) {
    const res = await api.get(`/t/${tenant}/me/google-calendar/status`)
    return res.data
  },

  async startMyGoogleCalendarConnect(tenant, returnTo = '') {
    const params = { mode: 'individual' }
    if (returnTo) params.return_to = returnTo
    const res = await api.get(`/t/${tenant}/me/google-calendar/connect`, { params })
    return res.data
  },

  async disconnectMyGoogleCalendar(tenant) {
    const res = await api.post(`/t/${tenant}/me/google-calendar/disconnect`, {})
    return res.data
  },

  async startClinicGoogleCalendarConnect(tenant, { mode = 'clinic', doctorId = null, returnTo = '' } = {}) {
    const params = { mode }
    if (doctorId) params.doctor_id = doctorId
    if (returnTo) params.return_to = returnTo
    const res = await api.get(`/t/${tenant}/admin/integrations/google-calendar/connect`, { params })
    return res.data
  },

  async disconnectAdminGoogleCalendar(tenant, doctorId = null) {
    const payload = doctorId ? { doctor_id: doctorId } : {}
    const res = await api.post(`/t/${tenant}/admin/integrations/google-calendar/disconnect`, payload)
    return res.data
  },

  async getGoogleCalendarSummary(tenant) {
    const res = await api.get(`/t/${tenant}/admin/integrations/google-calendar/summary`)
    return res.data
  },

  async updateUserVisibility(tenant, userId, payload) {
    const res = await api.patch(`/t/${tenant}/admin/users/${userId}/visibility`, payload)
    return res.data
  },

  async dismissClinicalAccessNotice(tenant) {
    const res = await api.post(`/t/${tenant}/admin/notices/clinical-access/dismiss`, {})
    return res.data
  },

  async confirmAppointment(tenant, appointmentId) {
    const res = await api.post(`/t/${tenant}/admin/appointments/${appointmentId}/confirm`, {})
    return res.data
  },

  async bulkConfirmAppointments(tenant, ids) {
    const res = await api.post(`/t/${tenant}/admin/appointments/confirm`, { ids })
    return res.data
  },

  async declineAppointment(tenant, appointmentId, reasonCategory = 'clinic') {
    const res = await api.post(`/t/${tenant}/admin/appointments/${appointmentId}/decline`, {
      reason_category: reasonCategory,
    })
    return res.data
  },

  async listAppointmentNotifications(tenant, appointmentId) {
    const res = await api.get(`/t/${tenant}/admin/appointments/${appointmentId}/notifications`)
    return res.data
  },

  async listNotifications(tenant, params = {}) {
    const res = await api.get(`/t/${tenant}/admin/notifications`, { params })
    return Array.isArray(res.data) ? res.data : []
  },

  async listNotificationTemplates(tenant) {
    const res = await api.get(`/t/${tenant}/admin/notification-templates`)
    return Array.isArray(res.data) ? res.data : []
  },

  async updateNotificationTemplate(tenant, templateId, payload) {
    const res = await api.patch(`/t/${tenant}/admin/notification-templates/${templateId}`, payload)
    return res.data
  },

  async getSettings(tenant) {
    const res = await api.get(`/t/${tenant}/admin/settings`)
    return res.data
  },

  async updateSettings(tenant, payload) {
    const res = await api.patch(`/t/${tenant}/admin/settings`, payload)
    return res.data
  },

  async testWhatsAppCloudConnection(tenant) {
    const res = await api.post(`/t/${tenant}/admin/whatsapp/test`)
    return res.data
  },

  async reviewSwahiliTemplate(tenant, templateId) {
    const res = await api.post(`/t/${tenant}/admin/notification-templates/${templateId}/review`, {
      reviewed: true,
    })
    return res.data
  },

  async acceptTemplateCategoryMismatch(tenant, templateId) {
    const res = await api.post(`/t/${tenant}/admin/notification-templates/${templateId}/accept-category`)
    return res.data
  },

  async submitWhatsAppTemplate(tenant, templateId) {
    const res = await api.post(`/t/${tenant}/admin/notification-templates/${templateId}/submit`)
    return res.data
  },

  async refreshWhatsAppTemplate(tenant, templateId) {
    const res = await api.post(`/t/${tenant}/admin/notification-templates/${templateId}/refresh`)
    return res.data
  },

  async refreshAllWhatsAppTemplates(tenant) {
    const res = await api.post(`/t/${tenant}/admin/notification-templates/refresh`)
    return res.data
  },

  async getDoctorCalendar(tenant, doctorId, { from, to } = {}) {
    const params = {}
    if (from) params.from = from
    if (to) params.to = to
    const res = await api.get(`/t/${tenant}/admin/doctors/${doctorId}/calendar`, { params })
    return res.data
  },

  async dismissCalendarConflict(tenant, conflictId) {
    const res = await api.post(`/t/${tenant}/admin/calendar-conflicts/${conflictId}/dismiss`, {})
    return res.data
  },

  async exportAppointmentsCSV(tenant, { doctorId, from, to } = {}) {
    const params = {}
    if (doctorId) params.doctor_id = doctorId
    if (from) params.from = from
    if (to) params.to = to
    const res = await api.get(`/t/${tenant}/admin/appointments/export`, { params, responseType: 'text' })
    return res.data
  },

  async previewDoctorUnavailability(tenant, payload) {
    const res = await api.post(`/t/${tenant}/admin/doctor-unavailability/preview`, payload)
    return res.data
  },

  async previewBulkNotice(tenant, payload) {
    const res = await api.post(`/t/${tenant}/admin/bulk-notice/preview`, payload)
    return res.data
  },

  async listNotificationBatches(tenant) {
    const res = await api.get(`/t/${tenant}/admin/notification-batches`)
    return Array.isArray(res.data) ? res.data : []
  },

  async getNotificationBatch(tenant, batchId) {
    const res = await api.get(`/t/${tenant}/admin/notification-batches/${batchId}`)
    return res.data
  },

  async confirmNotificationBatch(tenant, batchId, confirmCount) {
    const res = await api.post(`/t/${tenant}/admin/notification-batches/${batchId}/confirm`, {
      confirm_count: Number(confirmCount),
    })
    return res.data
  },

  async cancelNotificationBatch(tenant, batchId) {
    const res = await api.post(`/t/${tenant}/admin/notification-batches/${batchId}/cancel`, {})
    return res.data
  },
}
