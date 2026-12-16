// The shell's component kit, bound to the contract's structural types.
//
// A page lives in another application, so it cannot import these modules; it gets
// them through its context instead. One implementation of each control, one set of
// compiled styles, and a page that still looks like the rest of the console.

import type { PortalUIText } from './contract'
import { Alert } from '../components/ui/alert'
import { Combobox } from '../components/ui/combobox'
import { DatePicker } from '../components/ui/date-picker'
import { Drawer, DrawerContent, DrawerFooter, DrawerTrigger } from '../components/ui/drawer'
import { FileDropzone } from '../components/ui/file-dropzone'
import { Popover } from '../components/ui/popover'
import { Avatar } from '../components/ui/avatar'
import { Badge } from '../components/ui/badge'
import { Checkbox } from '../components/ui/checkbox'
import { Kbd } from '../components/ui/kbd'
import { Progress } from '../components/ui/progress'
import { Radio, RadioGroup } from '../components/ui/radio-group'
import { Segmented } from '../components/ui/segmented'
import { Button } from '../components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '../components/ui/card'
import { EmptyState } from '../components/ui/empty-state'
import { FormField } from '../components/ui/form-field'
import { Input } from '../components/ui/input'
import { Pagination } from '../components/ui/pagination'
import { Skeleton } from '../components/ui/skeleton'
import { StatusBadge, toneForStatus } from '../components/ui/status-badge'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '../components/ui/table'
import { PageHeader } from '../components/page-header'
import { ConfirmDialog } from '../components/ui/confirm-dialog'
import { MetricCard } from '../components/ui/metric-card'
import { Tooltip, TooltipContent, TooltipTrigger } from '../components/ui/tooltip'
import { Separator } from '../components/ui/separator'
import { Switch } from '../components/ui/switch'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '../components/ui/tabs'
import { Textarea } from '../components/ui/textarea'
import { Spinner } from '../components/ui/spinner'
import { HeightResizeHandle } from '../components/ui/resize-handle'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubContent,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '../components/ui/dropdown-menu'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '../components/ui/dialog'
import { FilePanelSlot } from './FilePanelSlot'
import { TaskProcessSlot } from './TaskProcessSlot'
import { JsonView } from '../components/JsonView'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '../components/ui/select'

export const portalUI: PortalUIText = {
  Button,
  Input,
  toneForStatus,
  JsonView,
  Card,
  CardHeader,
  CardTitle,
  CardDescription,
  CardContent,
  Badge,
  Skeleton,
  EmptyState,
  Table,
  TableHeader,
  TableBody,
  TableRow,
  TableHead,
  TableCell,
  Pagination,
  StatusBadge,
  PageHeader,
  FormField,
  Select,
  SelectTrigger,
  SelectValue,
  SelectContent,
  SelectItem,
  MetricCard,
  Tooltip,
  TooltipTrigger,
  TooltipContent,
  ConfirmDialog,
  Separator,
  Switch,
  Tabs,
  TabsList,
  TabsTrigger,
  TabsContent,
  Dialog,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogFooter,
  FilePanel: FilePanelSlot,
  TaskProcess: TaskProcessSlot,
  Textarea,
  Spinner,
  DropdownMenu,
  DropdownMenuTrigger,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuSub,
  DropdownMenuSubTrigger,
  DropdownMenuSubContent,
  HeightResizeHandle,
  Checkbox,
  Radio,
  RadioGroup,
  Alert,
  Progress,
  Kbd,
  Avatar,
  Segmented,
  Drawer,
  DrawerTrigger,
  DrawerContent,
  DrawerFooter,
  Popover,
  FileDropzone,
  Combobox,
  DatePicker,
}
