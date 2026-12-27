import adminAccessKeys from './adminAccessKeys'
import mcp from './mcp'
import tickets from './tickets'
import landing from './landing'
import common from './common'
import dashboard from './dashboard'
import channelMonitorV2 from './channelMonitorV2'
import channelDetection from './channelDetection'
import batchImage from './batchImage'
import workbench from './workbench'
import admin from './admin'
import misc from './misc'

export default {
  adminAccessKeys,
  mcp,
  tickets,
  ...landing,
  ...common,
  ...dashboard,
  ...channelMonitorV2,
  channelDetection,
  ...batchImage,
  workbench,
  admin,
  ...misc,
}
