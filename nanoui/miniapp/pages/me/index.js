const BACKEND = 'http://localhost:8088'

Page({
  data: {
    account: null,
    subscription: null,
    error: '',
  },

  onShow() {
    const token = wx.getStorageSync('nanoui_token')
    if (!token) {
      this.setData({ error: 'Not signed in yet' })
      return
    }
    this.request('/api/miniapp/account', token).then((account) => this.setData({ account }))
    this.request('/api/miniapp/subscription', token).then((subscription) =>
      this.setData({ subscription }),
    )
  },

  request(path, token) {
    const self = this
    return new Promise((resolve) => {
      wx.request({
        url: `${BACKEND}${path}`,
        method: 'GET',
        header: { Authorization: `Bearer ${token}` },
        success(r) {
          if (r.statusCode === 200) {
            resolve(r.data)
          } else {
            self.setData({ error: `${path}: ${r.statusCode}` })
            resolve(null)
          }
        },
        fail() {
          self.setData({ error: 'backend unreachable' })
          resolve(null)
        },
      })
    })
  },

  goSubscription() {
    wx.navigateTo({ url: '/pages/subscription/index' })
  },
})
