// 用户状态管理
import { defineStore } from 'pinia'
import { ref, computed } from 'vue'
import { getMe } from '../api/auth.js'

export const useUserStore = defineStore('user', () => {
  // State
  const user = ref(null)
  const token = ref(localStorage.getItem('token') || '')
  const isLoading = ref(false)

  // Getters
  const isLoggedIn = computed(() => !!token.value)
  const username = computed(() => user.value?.username || '')
  const isAdmin = computed(() => user.value?.role === 'admin')

  // Actions
  function setToken(newToken) {
    token.value = newToken
    if (newToken) {
      localStorage.setItem('token', newToken)
      localStorage.setItem('loggedIn', 'true')
    } else {
      localStorage.removeItem('token')
      localStorage.removeItem('loggedIn')
    }
  }

  function setUser(userData) {
    user.value = userData
  }

  async function fetchUserInfo() {
    if (!token.value) return null
    
    isLoading.value = true
    try {
      const data = await getMe()
      user.value = data
      return data
    } catch (error) {
      console.error('获取用户信息失败:', error)
      return null
    } finally {
      isLoading.value = false
    }
  }

  function logout() {
    user.value = null
    token.value = ''
    localStorage.removeItem('token')
    localStorage.removeItem('loggedIn')
  }

  return {
    // State
    user,
    token,
    isLoading,
    // Getters
    isLoggedIn,
    username,
    isAdmin,
    // Actions
    setToken,
    setUser,
    fetchUserInfo,
    logout
  }
})
