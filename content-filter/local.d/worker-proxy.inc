milter = yes;
bind_socket = "*:{= env.MILTER_PORT =}";
timeout = 10s;
upstream "local" {
  default = yes;
  self_scan = yes;
}
# Otherwise, a client of this port could read files of this container.
allow_file_and_shm_inputs = false;
