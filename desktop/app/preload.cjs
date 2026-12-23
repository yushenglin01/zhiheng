'use strict'
const { contextBridge, ipcRenderer } = require('electron')
contextBridge.exposeInMainWorld(
  'desktop',
  Object.freeze({
    state: () => ipcRenderer.invoke('picker:state'),
    enter: (options) => ipcRenderer.invoke('picker:enter', options),
    forget: (origin) => ipcRenderer.invoke('picker:forget', origin),
    folder: () => ipcRenderer.invoke('picker:folder'),
    cancel: () => ipcRenderer.invoke('picker:cancel'),
  }),
)
