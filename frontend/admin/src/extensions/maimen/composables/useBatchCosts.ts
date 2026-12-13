import { ref } from 'vue'
import { adminAPI, type CardBatchCostRecord } from '@/api/admin'
import type { AdminCardSecretBatch } from '@/api/types'
import { notifyError, notifySuccess } from '@/utils/notify'

export function useBatchCosts(t: (key: string) => string) {
  const batchCostsMap = ref<Record<number, CardBatchCostRecord>>({})
  const showBatchCostModal = ref(false)
  const batchCostSaving = ref(false)
  const editingCostBatch = ref<AdminCardSecretBatch | null>(null)
  const editingBatchUnitCost = ref('')

  const loadBatchCostsForBatches = async (batches: AdminCardSecretBatch[]) => {
    const batchIds = batches
      .map((b) => Number(b?.id || 0))
      .filter((id) => Number.isFinite(id) && id > 0)
    if (batchIds.length === 0) {
      batchCostsMap.value = {}
      return
    }
    try {
      const costRes = await adminAPI.getCardBatchCosts(batchIds)
      const rawItems = costRes.data?.data?.items
      const nextMap: Record<number, CardBatchCostRecord> = {}
      if (Array.isArray(rawItems)) {
        rawItems.forEach((item: CardBatchCostRecord) => {
          const bid = Number(item?.batch_id || 0)
          if (bid > 0) nextMap[bid] = item
        })
      } else if (rawItems && typeof rawItems === 'object') {
        Object.entries(rawItems as Record<string, CardBatchCostRecord>).forEach(([key, item]) => {
          const bid = Number(item?.batch_id || key || 0)
          if (bid > 0 && item) nextMap[bid] = item
        })
      }
      batchCostsMap.value = nextMap
    } catch {
      batchCostsMap.value = {}
    }
  }

  const getBatchCostInfo = (batchId: number): CardBatchCostRecord | null => {
    return batchCostsMap.value[Number(batchId)] || null
  }

  const openBatchCostModal = (batch: AdminCardSecretBatch) => {
    editingCostBatch.value = batch
    const existing = getBatchCostInfo(Number(batch.id || 0))
    editingBatchUnitCost.value =
      existing && existing.cost_confirmed ? String(existing.unit_cost) : ''
    showBatchCostModal.value = true
  }

  const submitBatchCostModal = async () => {
    if (!editingCostBatch.value) return
    const parsed = Number(editingBatchUnitCost.value)
    if (!Number.isFinite(parsed) || parsed < 0) return
    batchCostSaving.value = true
    try {
      const batchId = Number(editingCostBatch.value.id)
      const res = await adminAPI.saveCardBatchCost(batchId, {
        unit_cost: parsed,
        confirmed: true,
      })
      if (res.data?.data) {
        batchCostsMap.value = {
          ...batchCostsMap.value,
          [batchId]: res.data.data,
        }
      }
      notifySuccess(t('admin.cardSecrets.batchCostSaved'))
      showBatchCostModal.value = false
    } catch (err: any) {
      notifyError(err?.response?.data?.msg || err?.message)
    } finally {
      batchCostSaving.value = false
    }
  }

  return {
    batchCostsMap,
    showBatchCostModal,
    batchCostSaving,
    editingCostBatch,
    editingBatchUnitCost,
    loadBatchCostsForBatches,
    getBatchCostInfo,
    openBatchCostModal,
    submitBatchCostModal,
  }
}
