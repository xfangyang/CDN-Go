# stop the script job 102 started; it blocked while scanning (most likely on a named pipe)
pkill -f '/root/urlauth.py' && echo stopped || echo 'not running'
