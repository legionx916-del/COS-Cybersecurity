package ipc

import (
    "bufio"
    "net"
)

type IPCClient struct {
    conn net.Conn
}

func NewIPCClient(c net.Conn) *IPCClient {
    return &IPCClient{conn: c}
}

func (i *IPCClient) Send(data []byte) error {
    _, err := i.conn.Write(data)
    return err
}

func (i *IPCClient) Receive() ([]byte, error) {
    reader := bufio.NewReader(i.conn)
    msg, err := reader.ReadBytes('\n')
    if err != nil {
        return nil, err
    }
    return msg, nil
}
