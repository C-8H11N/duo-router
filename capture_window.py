import ctypes
import sys
import time

from PIL import ImageGrab


class RECT(ctypes.Structure):
    _fields_ = [("left", ctypes.c_long), ("top", ctypes.c_long),
                ("right", ctypes.c_long), ("bottom", ctypes.c_long)]


class POINT(ctypes.Structure):
    _fields_ = [("x", ctypes.c_long), ("y", ctypes.c_long)]


hwnd = int(sys.argv[1])
out = sys.argv[2]
user32 = ctypes.windll.user32
user32.ShowWindow(hwnd, 9)
user32.SetForegroundWindow(hwnd)
time.sleep(1.2)
rc = RECT()
user32.GetClientRect(hwnd, ctypes.byref(rc))
pt = POINT(0, 0)
user32.ClientToScreen(hwnd, ctypes.byref(pt))
img = ImageGrab.grab(bbox=(pt.x, pt.y, pt.x + rc.right, pt.y + rc.bottom))
img.save(out)
print(out, img.size)