const BACKEND = 'http://localhost:8088'

Page({
  data: {
    token: '',
    account: null,
    subscription: null,
    plans: [],
    creating: false,
    error: '',
  },

  onShow() {
    const token = wx.getStorageSync('nanoui_token')
    if (!token) {
      this.loginAndLoad()
      return
    }
    this.setData({ token })
    this.loadAll(token)
  },

  loginAndLoad() {
    const self = this
    wx.login({
      success(res) {
        if (!res.code) {
          self.setData({ error: 'wx.login failed' })
          return
        }
        wx.request({
          url: `${BACKEND}/api/auth/wechat/login`,
          method: 'POST',
          data: { code: res.code },
          header: { 'Content-Type': 'application/json' },
          success(r) {
            if (r.statusCode !== 200 || !r.data.access_token) {
              self.setData({ error: `login failed: ${r.statusCode}` })
              return
            }
            wx.setStorageSync('nanoui_token', r.data.access_token)
            self.setData({ token: r.data.access_token })
            self.loadAll(r.data.access_token)
          },
          fail() {
            self.setData({ error: 'backend unreachable' })
          },
        })
      },
    })
  },

  loadAll(token) {
    this.request('/api/miniapp/account', token).then((account) => this.setData({ account }))
    this.request('/api/miniapp/subscription', token).then((subscription) =>
      this.setData({ subscription }),
    )
    this.request('/api/miniapp/plans', token).then((plans) => this.setData({ plans }))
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

  subscribe(e) {
    const planCode = e.currentTarget.dataset.code
    const token = this.data.token
    if (!planCode || !token || this.data.creating) return

    this.setData({ creating: true, error: '' })
    const self = this
    wx.request({
      url: `${BACKEND}/api/miniapp/orders`,
      method: 'POST',
      data: { plan_code: planCode },
      header: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${token}`,
      },
      success(r) {
        self.setData({ creating: false })
        if (r.statusCode === 201) {
          wx.showModal({
            title: 'Order created',
            content: `Order ${r.data.order_no} for ${(r.data.amount_cents / 100).toFixed(2)} ${r.data.currency}.`,
            showCancel: false,
          })
        } else {
          self.setData({ error: r.data.error || `order failed: ${r.statusCode}` })
        }
      },
      fail() {
        self.setData({ creating: false, error: 'backend unreachable' })
      },
    })
  },
})
