import { ref, computed } from 'vue'

/**
 * 多选功能管理
 * @param {Ref<Array>} items - 可选项列表
 * @param {Object} options - 配置项
 * @returns {Object} 选择相关状态和函数
 */
export function useSelection(items, options = {}) {
  const { 
    keyField = 'id',  // 唯一标识字段
    maxSelection = Infinity  // 最大选择数量
  } = options

  // 选中的ID集合
  const selected = ref(new Set())
  // 最后选中的项（用于Shift范围选择）
  const lastSelected = ref(null)
  // 框选状态
  const isBoxSelecting = ref(false)
  const boxStart = ref({ x: 0, y: 0 })
  const boxEnd = ref({ x: 0, y: 0 })

  // 选中的项列表
  const selectedItems = computed(() => {
    return items.value.filter(item => selected.value.has(item[keyField]))
  })

  // 选中数量
  const selectedCount = computed(() => selected.value.size)

  // 是否全选
  const isAllSelected = computed(() => {
    return items.value.length > 0 && selected.value.size === items.value.length
  })

  /**
   * 切换选择
   * @param {Object} item - 选中的项
   * @param {boolean} isMulti - 是否多选模式(Ctrl/Cmd)
   */
  const toggleSelect = (item, isMulti = false) => {
    const key = item[keyField]
    
    if (!isMulti) {
      // 单选模式：清除其他选择
      if (selected.value.size === 1 && selected.value.has(key)) {
        selected.value.clear()
        lastSelected.value = null
      } else {
        selected.value.clear()
        selected.value.add(key)
        lastSelected.value = item
      }
    } else {
      // 多选模式
      if (selected.value.has(key)) {
        selected.value.delete(key)
      } else {
        if (selected.value.size < maxSelection) {
          selected.value.add(key)
          lastSelected.value = item
        }
      }
    }
  }

  /**
   * 范围选择(Shift+点击)
   * @param {Object} toItem - 目标项
   */
  const rangeSelect = (toItem) => {
    if (!lastSelected.value) {
      toggleSelect(toItem)
      return
    }

    const fromIndex = items.value.findIndex(i => i[keyField] === lastSelected.value[keyField])
    const toIndex = items.value.findIndex(i => i[keyField] === toItem[keyField])
    
    if (fromIndex === -1 || toIndex === -1) return

    const [start, end] = fromIndex < toIndex ? [fromIndex, toIndex] : [toIndex, fromIndex]
    
    for (let i = start; i <= end; i++) {
      const key = items.value[i][keyField]
      if (selected.value.size < maxSelection) {
        selected.value.add(key)
      }
    }
    
    lastSelected.value = toItem
  }

  /**
   * 全选/取消全选
   */
  const toggleSelectAll = () => {
    if (isAllSelected.value) {
      selected.value.clear()
    } else {
      items.value.forEach(item => {
        if (selected.value.size < maxSelection) {
          selected.value.add(item[keyField])
        }
      })
    }
  }

  /**
   * 清空选择
   */
  const clearSelection = () => {
    selected.value.clear()
    lastSelected.value = null
  }

  /**
   * 判断是否选中
   */
  const isSelected = (item) => {
    return selected.value.has(item[keyField])
  }

  /**
   * 开始框选
   */
  const startBoxSelect = (event) => {
    isBoxSelecting.value = true
    boxStart.value = { x: event.clientX, y: event.clientY }
    boxEnd.value = { x: event.clientX, y: event.clientY }
  }

  /**
   * 更新框选区域
   */
  const updateBoxSelect = (event) => {
    if (!isBoxSelecting.value) return
    boxEnd.value = { x: event.clientX, y: event.clientY }
  }

  /**
   * 结束框选
   */
  const endBoxSelect = (getItemElements) => {
    if (!isBoxSelecting.value) return
    
    isBoxSelecting.value = false
    
    // 计算框选矩形
    const rect = {
      left: Math.min(boxStart.value.x, boxEnd.value.x),
      top: Math.min(boxStart.value.y, boxEnd.value.y),
      right: Math.max(boxStart.value.x, boxEnd.value.x),
      bottom: Math.max(boxStart.value.y, boxEnd.value.y)
    }
    
    // 获取所有项的元素位置
    const elements = getItemElements()
    elements.forEach(({ item, element }) => {
      const itemRect = element.getBoundingClientRect()
      // 检查是否与框选区域相交
      if (itemRect.left < rect.right && 
          itemRect.right > rect.left && 
          itemRect.top < rect.bottom && 
          itemRect.bottom > rect.top) {
        if (selected.value.size < maxSelection) {
          selected.value.add(item[keyField])
        }
      }
    })
  }

  return {
    selected,
    selectedItems,
    selectedCount,
    isAllSelected,
    isBoxSelecting,
    boxStart,
    boxEnd,
    toggleSelect,
    rangeSelect,
    toggleSelectAll,
    clearSelection,
    isSelected,
    startBoxSelect,
    updateBoxSelect,
    endBoxSelect
  }
}

export default useSelection
